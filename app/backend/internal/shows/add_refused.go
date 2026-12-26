package shows

import (
	"context"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
)

// refuseShow is the error for a show that is already in the Library or on the
// Never-add list, asked before the folder is listed and inside the write.
func refuseShow(ctx context.Context, db database.Querier, ids map[string]string) error {
	if existing, err := library.ShowByIDs(ctx, db, ids); err != nil {
		return err
	} else if existing != 0 {
		return &ShowAlreadyAddedError{TitleID: existing}
	}
	if on, err := library.ShowOnNeverAdd(ctx, db, ids); err != nil {
		return err
	} else if on {
		return ErrShowNeverAdd
	}
	return nil
}
