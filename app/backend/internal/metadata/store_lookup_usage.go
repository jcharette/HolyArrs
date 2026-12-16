package metadata

import (
	"context"
	"database/sql"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// CacheUse is what one kind of kept answer takes in lookup_cache; the kind
// is the key up to its first "|".
type CacheUse struct {
	Kind  string `json:"kind"`
	Rows  int64  `json:"rows"`
	Bytes int64  `json:"bytes"`
}

// clearBatch is how many rows one write removes, so the writer is never
// held for long.
const clearBatch = 1000

const (
	usageSQL = `SELECT CASE WHEN instr(key,'|')>0 THEN substr(key,1,instr(key,'|')-1) ELSE 'other' END AS kind,
		count(*), coalesce(sum(length(body)+length(key)),0) FROM lookup_cache GROUP BY kind ORDER BY 3 DESC`
	capTotalSQL = "SELECT coalesce(sum(length(body)+length(key)),0) FROM lookup_cache"
)

// Usage lists what each kind of kept answer takes (stored bytes).
func (c LookupCache) Usage(ctx context.Context) ([]CacheUse, error) {
	rows, err := c.Store.Read().QueryContext(ctx, usageSQL)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CacheUse
	for rows.Next() {
		var u CacheUse
		if err := rows.Scan(&u.Kind, &u.Rows, &u.Bytes); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// Clear removes kept answers fetched since the given time (zero: all of
// them) and returns how many went. They are only copies of what outside
// services said, fetched again when a page needs them.
func (c LookupCache) Clear(ctx context.Context, since time.Time) (int64, error) {
	var total int64
	for {
		var n int64
		err := c.Store.Write(ctx, func(tx *sql.Tx) error {
			var res sql.Result
			var err error
			if since.IsZero() {
				res, err = tx.Exec("DELETE FROM lookup_cache WHERE key IN (SELECT key FROM lookup_cache LIMIT ?)", clearBatch)
			} else {
				res, err = tx.Exec("DELETE FROM lookup_cache WHERE key IN (SELECT key FROM lookup_cache WHERE fetched_at >= ? LIMIT ?)", database.FormatTime(since), clearBatch)
			}
			if err == nil {
				n, err = res.RowsAffected()
			}
			return err
		})
		total += n
		if err != nil || n < clearBatch {
			return total, err
		}
		if err := ctx.Err(); err != nil {
			return total, err
		}
	}
}

// CapTo drops the oldest answers until the table holds at most max stored
// bytes (down to 90% of it, so the next writes need no trim) and returns
// how many went. max <= 0 means no limit.
func (c LookupCache) CapTo(ctx context.Context, max int64) (int64, error) {
	if max <= 0 {
		return 0, nil
	}
	var total int64
	if err := c.Store.Read().QueryRowContext(ctx, capTotalSQL).Scan(&total); err != nil || total <= max {
		return 0, err
	}
	excess := total - max + max/10
	var removed int64
	for excess > 0 {
		var n, freed int64
		err := c.Store.Write(ctx, func(tx *sql.Tx) error {
			rows, err := tx.Query("SELECT key, length(body)+length(key) FROM lookup_cache ORDER BY fetched_at LIMIT ?", clearBatch)
			if err != nil {
				return err
			}
			var keys []any
			for rows.Next() && freed < excess {
				var k string
				var sz int64
				if err := rows.Scan(&k, &sz); err != nil {
					_ = rows.Close()
					return err
				}
				keys = append(keys, k)
				freed += sz
			}
			if err := rows.Err(); err != nil {
				_ = rows.Close()
				return err
			}
			_ = rows.Close()
			for _, k := range keys {
				res, err := tx.Exec("DELETE FROM lookup_cache WHERE key = ?", k)
				if err != nil {
					return err
				}
				x, _ := res.RowsAffected()
				n += x
			}
			return nil
		})
		removed += n
		excess -= freed
		if err != nil || n == 0 {
			return removed, err
		}
		if err := ctx.Err(); err != nil {
			return removed, err
		}
	}
	return removed, nil
}

// PackOld compresses up to limit rows that were stored before packing
// existed, and returns how many it packed (0: nothing is left to do).
func (c LookupCache) PackOld(ctx context.Context, limit int) (int, error) {
	type row struct {
		key  string
		body []byte
	}
	var todo []row
	rows, err := c.Store.Read().QueryContext(ctx, "SELECT key, body FROM lookup_cache WHERE length(body) >= ? AND substr(body,1,2) <> x'1f8b' LIMIT ?", packMin, limit)
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.key, &r.body); err != nil {
			_ = rows.Close()
			return 0, err
		}
		if p := pack(r.body); len(p) < len(r.body) {
			r.body = p
			todo = append(todo, r)
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return 0, err
	}
	_ = rows.Close()
	if len(todo) == 0 {
		return 0, nil
	}
	err = c.Store.Write(ctx, func(tx *sql.Tx) error {
		for _, r := range todo {
			if _, err := tx.Exec("UPDATE lookup_cache SET body = ? WHERE key = ?", r.body, r.key); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return len(todo), nil
}

// PoolUsage is what the members' Explore suggestions take.
func (c LookupCache) PoolUsage(ctx context.Context) (rows, bytes int64, err error) {
	err = c.Store.Read().QueryRowContext(ctx, "SELECT count(*), coalesce(sum(length(pool)),0) FROM explore_pool").Scan(&rows, &bytes)
	return rows, bytes, err
}

// ClearPools removes the Explore suggestions built since the given time
// (zero: all); the daily job builds them again.
func (c LookupCache) ClearPools(ctx context.Context, since time.Time) (int64, error) {
	var n int64
	err := c.Store.Write(ctx, func(tx *sql.Tx) error {
		var res sql.Result
		var err error
		if since.IsZero() {
			res, err = tx.Exec("DELETE FROM explore_pool")
		} else {
			res, err = tx.Exec("DELETE FROM explore_pool WHERE built_at >= ?", database.FormatTime(since))
		}
		if err == nil {
			n, err = res.RowsAffected()
		}
		return err
	})
	return n, err
}
