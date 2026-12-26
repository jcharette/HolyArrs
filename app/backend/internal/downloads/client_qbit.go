package downloads

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/doctor"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// qbitSignInPause is how long a refused sign-in is remembered. Retrying sooner only adds failed attempts, and qBittorrent bans an address after a few.
var qbitSignInPause = 5 * time.Minute

// ErrQbitKeyRefused means the client rejected the API key. Only 5.2 and newer know keys.
var ErrQbitKeyRefused = fmt.Errorf("%w: qBittorrent turned down the API key (it needs qBittorrent 5.2 or newer)", ErrAuth)

// ErrQbitSignInNeeded means qBittorrent asked for a sign-in, but none is set
// because the Downloader was saved for a client that trusts our address.
var ErrQbitSignInNeeded = fmt.Errorf("%w: qBittorrent asks for a sign-in, and none is set", ErrAuth)

// ErrQbitBanned means the client banned this address for too many failed sign-ins.
var ErrQbitBanned = fmt.Errorf("%w: qBittorrent has banned this address after failed sign-ins; wait for the ban to end (an hour by default)", ErrAuth)

// errBadHash stops an id that is not an info hash from reaching the client.
var errBadHash = errors.New("not a torrent info hash")

// Qbittorrent is the engine for qBittorrent's web API. It signs in with an API key, with a user and password, or with neither when the client trusts our address.
// refusedAt and refusedErr hold the last refused sign-in; ver and verAt cache the API version.
type Qbittorrent struct {
	base       string
	http       *http.Client
	key        string
	user, pass string
	signInMu   sync.Mutex
	signInCall *qbitSignIn
	refusedAt  time.Time
	refusedErr error
	verMu      sync.Mutex
	ver        [3]int
	verAt      time.Time
	// noFeedAt is when the client last turned out to have no change feed (a
	// qBittorrent stand-in such as Decypharr or zurg), in Unix seconds; 0
	// while it has one.
	noFeedAt atomic.Int64
	// cats are the Downloader's own categories; Pause all and Resume all
	// touch only torrents in them.
	cats []string
	// annMu guards ann, the last per-torrent answer of trackerWorks (see settleAnnounce).
	annMu sync.Mutex
	ann   map[string]announceSeen
}

// qbitTorrent is one row of torrents/info. Pointer fields are the ones older clients leave out.
type qbitTorrent struct {
	Hash string `json:"hash"`
	// InfohashV1 differs from Hash for a hybrid torrent, which qBittorrent lists by its v2 hash.
	InfohashV1  string   `json:"infohash_v1"`
	Name        string   `json:"name"`
	Category    string   `json:"category"`
	Tags        string   `json:"tags"` // comma separated
	SavePath    string   `json:"save_path"`
	ContentPath string   `json:"content_path"`
	Size        int64    `json:"size"`
	Progress    float64  `json:"progress"`
	DLSpeed     int64    `json:"dlspeed"`
	UPSpeed     int64    `json:"upspeed"`
	NumSeeds    int      `json:"num_seeds"`
	NumLeechs   int      `json:"num_leechs"`
	NumComplete int      `json:"num_complete"`
	NumIncompl  int      `json:"num_incomplete"`
	Avail       *float64 `json:"availability"`
	ETA         int64    `json:"eta"`
	State       string   `json:"state"`
	AddedOn     int64    `json:"added_on"`
	Ratio       float64  `json:"ratio"`
	RatioLimit  *float64 `json:"ratio_limit"`
	SeedLimit   *int64   `json:"seeding_time_limit"`
	IdleLimit   *int64   `json:"inactive_seeding_time_limit"`
	ShareAction string   `json:"share_limit_action"`
	ShareMode   string   `json:"share_limits_mode"`
	DoneOn      int64    `json:"completion_on"`
	QueuePos    int      `json:"priority"`
	Tracker     string   `json:"tracker"`
	Trackers    int      `json:"trackers_count"`
	TrackerErr  bool     `json:"has_tracker_error"`
	TrackerWarn bool     `json:"has_tracker_warning"`
	OtherErr    bool     `json:"has_other_announce_error"`
	DLLimit     int64    `json:"dl_limit"`
	UPLimit     int64    `json:"up_limit"`
	LastAct     int64    `json:"last_activity"`
	SeedTime    int64    `json:"seeding_time"`
	SeenDone    int64    `json:"seen_complete"`
	Uploaded    int64    `json:"uploaded"`
	TimeActive  int64    `json:"time_active"`

	// DownloadPath is the temporary folder for unfinished data, when the client uses one.
	DownloadPath string `json:"download_path"`
}

// NewQbittorrent returns an engine with no credentials. The client gets its own cookie jar, and a caller's client is copied so its settings stay untouched.
func NewQbittorrent(base string, h *http.Client) *Qbittorrent {
	if h == nil {
		h = &http.Client{Timeout: clientTimeout}
	}
	if h.Jar == nil {
		c := *h
		c.Jar, _ = cookiejar.New(nil)
		h = &c
	}
	return &Qbittorrent{base: strings.TrimRight(base, "/"), http: h}
}

// NewQbittorrentKey returns an engine that signs in with an API key.
func NewQbittorrentKey(base, key string, h *http.Client) *Qbittorrent {
	q := NewQbittorrent(base, h)
	q.key = strings.TrimSpace(key)
	return q
}

// NewQbittorrentLogin returns an engine that signs in with a user and password. An empty user means no sign-in.
func NewQbittorrentLogin(base, user, pass string, h *http.Client) *Qbittorrent {
	q := NewQbittorrent(base, h)
	if user != "" {
		q.user, q.pass = user, pass
	}
	return q
}

// Health reads the client version. A key with a client older than 5.2 passes only because the client trusts the address, so a note says so.
func (q *Qbittorrent) Health(ctx context.Context) (Health, error) {
	b, err := q.call(ctx, http.MethodGet, "app/version", nil)
	if errors.Is(err, ErrNotFound) {
		return Health{}, doctor.Mark(doctor.NotFound, errors.New("qbittorrent app/version: 404 Not Found"))
	}
	if err != nil {
		return Health{}, err
	}
	// A version is one short word; a page means another app holds the port.
	if v := strings.TrimSpace(string(b)); len(v) > 40 || strings.HasPrefix(v, "<") || strings.HasPrefix(v, "{") {
		return Health{}, doctor.Mark(doctor.WrongApp, errors.New("the address answered, but not like qBittorrent"))
	}
	h := Health{Version: strings.TrimSpace(string(b)), At: time.Now().UTC()}
	if q.key != "" && qbitBefore52(h.Version) {
		h.Note = "This qBittorrent is older than 5.2, so it ignores API keys; it answers only because it trusts this address."
	}
	return h, nil
}

// Keep the state seen at confirmation so the caller can check a paused retry
// without another round trip to the client.
func (r AddRequest) confirmedID(j Job) string {
	if r.confirmed != nil {
		*r.confirmed = j
	}
	return j.ID
}

// addRefused handles an add qBittorrent took nothing from. A torrent it already
// has in our category counts as a failure too, so it is looked for first; otherwise the no is
// about the torrent itself (debrid stand-ins send it when the provider refuses
// the file), another try gets the same answer, and the Release is turned down.
func (q *Qbittorrent) addRefused(ctx context.Context, hash string, r AddRequest) (string, error) {
	if r.Category != "" && releasename.ValidInfoHash(hash) && !r.Skip[hash] {
		if j, err := q.Get(ctx, hash); err == nil && sameCategory(j.Category, r.Category) && !r.Skip[j.ID] {
			return r.confirmedID(j), nil
		}
	}
	return "", releaseRefused{"qbittorrent refused the torrent"}
}

// errQbitNotListed says why a send stays unconfirmed when the torrent is not in the list.
var errQbitNotListed = errors.New("qBittorrent does not list this torrent (it keeps no history)")

// qbitConfirm is how often and how long an add that got an error is looked for.
var qbitConfirm = struct {
	tries int
	every time.Duration
}{6, 500 * time.Millisecond}

// Add sends a torrent file or link and returns its info hash when known, else empty. The category is created first; a 409 means it exists.
// The reply is checked for the plain text failure word since older clients answer 200 for it.
func (q *Qbittorrent) Add(ctx context.Context, r AddRequest) (string, error) {
	hash := strings.ToLower(r.InfoHash)
	if r.ReconcileOnly {
		// Without a hash the torrent cannot be looked up, but sending again is safe:
		// a send first looks for the torrent by the hash in its file.
		if !releasename.ValidInfoHash(hash) {
			return "", errors.Join(ErrUncertain, ErrNotArrived)
		}
		if r.Skip[hash] {
			return "", ErrUncertain
		}
		j, err := q.Get(ctx, hash)
		if errors.Is(err, ErrNotFound) {
			// qBittorrent keeps no history: a torrent that finished and was removed
			// (debrid stand-ins do this in seconds) looks the same as one never taken.
			return "", errors.Join(ErrUncertain, errQbitNotListed)
		}
		if err != nil || !sameCategory(j.Category, r.Category) || r.Skip[j.ID] {
			return "", errors.Join(ErrUncertain, err)
		}
		return j.ID, nil
	}
	if r.Category != "" {
		if _, err := q.call(ctx, http.MethodPost, "torrents/createCategory", url.Values{"category": {r.Category}}, http.StatusConflict); err != nil {
			return "", err
		}
	}
	var b []byte
	var err error
	var code int
	if len(r.File) > 0 {
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		if r.Category != "" {
			_ = mw.WriteField("category", r.Category)
		}
		if r.SavePath != "" {
			_ = mw.WriteField("savepath", r.SavePath)
		}
		if r.Stopped {
			// stopped since WebUI API 2.11, paused before it.
			_ = mw.WriteField("stopped", "true")
			_ = mw.WriteField("paused", "true")
		}
		if r.SeedGoal != nil {
			if r.SeedGoal.Ratio != nil {
				_ = mw.WriteField("ratioLimit", strconv.FormatFloat(*r.SeedGoal.Ratio, 'f', -1, 64))
			}
			if r.SeedGoal.Minutes != nil {
				_ = mw.WriteField("seedingTimeLimit", strconv.Itoa(*r.SeedGoal.Minutes))
			}
		}
		w, werr := mw.CreateFormFile("torrents", "release.torrent")
		if werr != nil {
			return "", werr
		}
		_, _ = w.Write(r.File)
		_ = mw.Close()
		code, b, err = q.callRaw(ctx, "torrents/add", mw.FormDataContentType(), body.Bytes(), http.StatusConflict, http.StatusUnsupportedMediaType)
	} else {
		f := url.Values{"urls": {r.URL}}
		if r.Category != "" {
			f.Set("category", r.Category)
		}
		if r.SavePath != "" {
			f.Set("savepath", r.SavePath)
		}
		if r.Stopped {
			// A stopped magnet never fetches its file list, so it runs until the list
			// arrives and qBittorrent (4.5+) stops it then, before any file data.
			f.Set("stopCondition", "MetadataReceived")
		}
		if r.SeedGoal != nil {
			if r.SeedGoal.Ratio != nil {
				f.Set("ratioLimit", strconv.FormatFloat(*r.SeedGoal.Ratio, 'f', -1, 64))
			}
			if r.SeedGoal.Minutes != nil {
				f.Set("seedingTimeLimit", strconv.Itoa(*r.SeedGoal.Minutes))
			}
		}
		code, b, err = q.callRaw(ctx, "torrents/add", "application/x-www-form-urlencoded", []byte(f.Encode()), http.StatusConflict)
	}
	// qBittorrent took nothing: old servers answer 200 "Fails.", API 2.14+ a 409.
	// Another app answering on the port is an error from callRaw, not a no.
	if err == nil && (code == http.StatusConflict || strings.TrimSpace(string(b)) == "Fails.") {
		return q.addRefused(ctx, hash, r)
	}
	if err == nil && code == http.StatusUnsupportedMediaType {
		return "", releaseRefused{"qbittorrent refused the torrent"}
	}
	if err != nil {
		// A 4xx answer (400 bad arguments) is a clear no; after a 408 or 429 the client may still take the torrent.
		refused := code >= 400 && code < 500 && code != http.StatusRequestTimeout && code != http.StatusTooManyRequests
		// A failed connect never reached qBittorrent, so another Downloader can take over.
		var op *net.OpError
		if errors.As(err, &op) && op.Op == "dial" {
			refused = true
		}
		if !releasename.ValidInfoHash(hash) || refused || errors.Is(err, ErrAuth) {
			return "", err
		}
		// qBittorrent may have taken the torrent and lost the answer (a timeout, or a
		// stand-in that errors while its provider is busy), so look before failing.
		// A torrent file shows up in the list a moment after the add, so look a few times.
		var getErr error
		for i := 0; i < qbitConfirm.tries && ctx.Err() == nil; i++ {
			if i > 0 {
				select {
				case <-ctx.Done():
				case <-time.After(qbitConfirm.every):
				}
			}
			var j Job
			if j, getErr = q.Get(ctx, hash); errors.Is(getErr, ErrNotFound) {
				continue
			}
			if getErr == nil && sameCategory(j.Category, r.Category) && !r.Skip[j.ID] {
				return r.confirmedID(j), nil
			}
			break
		}
		if errors.Is(getErr, ErrNotFound) {
			getErr = errQbitNotListed
		}
		return "", errors.Join(ErrUncertain, err, getErr)
	}
	if releasename.ValidInfoHash(hash) {
		return hash, nil
	}
	return "", nil
}

// HostOnly returns just the lowercase host of an address, so tracker passkeys in the path or query never reach the screen.
func HostOnly(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

// List returns the torrents in a category, or all when category is empty.
func (q *Qbittorrent) List(ctx context.Context, category string) ([]Job, error) {
	f := url.Values{}
	if category != "" {
		f.Set("category", category)
	}
	return q.info(ctx, f)
}

// ListAll returns every torrent in the client.
func (q *Qbittorrent) ListAll(ctx context.Context) ([]Job, error) {
	return q.info(ctx, url.Values{})
}

// Get returns one torrent with its files. A client that has no file list for it still returns the job.
func (q *Qbittorrent) Get(ctx context.Context, id string) (Job, error) {
	id = strings.ToLower(id)
	if !releasename.ValidInfoHash(id) {
		return Job{}, errBadHash
	}
	js, err := q.info(ctx, url.Values{"hashes": {id}})
	if err != nil {
		return Job{}, err
	}
	if len(js) != 1 || js[0].ID != id {
		return Job{}, ErrNotFound
	}
	j := js[0]
	if q.noFeedAt.Load() != 0 && j.Progress >= 1 {
		// Stand-ins name files in their own ways, so a finished download is
		// read from disk at its content path instead. Until then the names
		// still serve the fake-file check.
		return j, nil
	}
	b, err := q.call(ctx, http.MethodGet, "torrents/files", url.Values{"hash": {j.ID}})
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return j, nil
		}
		return Job{}, err
	}
	if err := json.Unmarshal(b, &j.Files); err != nil {
		return Job{}, fmt.Errorf("qbittorrent torrents/files: %w", err)
	}
	j.Files = rootedFileNames(j.Files, j.SavePath, j.ContentPath)
	return j, nil
}

// rootedFileNames reads file names that start with a slash, as some
// qBittorrent-API clients send them, relative to the content path, and
// rewrites them relative to the save path like qBittorrent's own. A content
// path that ends with a separator is one the client itself called a folder, so
// its bare file names are missing that folder and get it here: rdt-client
// answers that way for every torrent, a single file included, where the folder
// and the file in it share a name. In a list that mixes both kinds, a plain
// name is read the same way unless it already starts with the content folder.
// Names are left as they are when no name starts with a slash and the content
// path is not a folder, when the content path is that one file, or when it is
// not inside the save path; a climbing name keeps its ".." so the importer
// still refuses it.
func rootedFileNames(files []File, save, content string) []File {
	if content == "" || save == "" {
		return files
	}
	raw := strings.ReplaceAll(content, `\`, "/")
	// The trailing separator is the client's own word that this is a folder.
	folder := strings.HasSuffix(raw, "/")
	rooted := false
	for _, f := range files {
		rooted = rooted || strings.HasPrefix(strings.ReplaceAll(f.Name, `\`, "/"), "/")
	}
	s, c := path.Clean(strings.ReplaceAll(save, `\`, "/")), path.Clean(raw)
	prefix := ""
	switch {
	case c == s:
	case strings.HasPrefix(c, strings.TrimSuffix(s, "/")+"/"):
		prefix = strings.TrimPrefix(c, strings.TrimSuffix(s, "/")+"/")
	default:
		return files
	}
	// Several files below a content path that none of them starts with: that
	// path is their folder even without a trailing separator (rdt-client, #1544).
	if !rooted && !folder && len(files) > 1 && prefix != "" {
		folder = true
		for _, f := range files {
			if strings.HasPrefix(strings.ReplaceAll(f.Name, `\`, "/"), prefix+"/") {
				folder = false
			}
		}
	}
	// One bare file name under a content folder named otherwise, right in the save
	// path: qBittorrent defines the content path as that file or its top folder, so
	// it is the folder the client keeps the file in, as Sonarr and Radarr read it
	// (Decypharr, #2436). A deeper content path is a temp folder while downloading,
	// and a content path that is the name, but for case or qBittorrent's ".!qB"
	// mark on an incomplete file, is that file itself.
	if !rooted && !folder && len(files) == 1 && prefix != "" && !strings.Contains(prefix, "/") {
		n := strings.ReplaceAll(files[0].Name, `\`, "/")
		folder = !strings.Contains(n, "/") && !strings.HasPrefix(strings.ToLower(prefix), strings.ToLower(n))
	}
	if !rooted && !folder {
		return files
	}
	if !folder {
		for _, f := range files {
			if n := strings.ReplaceAll(f.Name, `\`, "/"); strings.HasPrefix(n, "/") && strings.TrimLeft(n, "/") == prefix {
				prefix = "" // the content path is this one file
			}
		}
	}
	out := make([]File, len(files))
	for i, f := range files {
		n := strings.ReplaceAll(f.Name, `\`, "/")
		plain := !strings.HasPrefix(n, "/")
		n = strings.TrimLeft(n, "/")
		// A name that already starts with the content folder is not prefixed
		// again. Under a folder content path, a name equal to the folder is the
		// file inside it, so that one still is.
		there := strings.HasPrefix(n, prefix+"/")
		if !folder {
			there = there || n == prefix
		}
		if prefix != "" && !(plain && there) {
			n = prefix + "/" + n
		}
		f.Name = n
		out[i] = f
	}
	return out
}

// Remove deletes a torrent, and its data when deleteFiles is set.
func (q *Qbittorrent) Remove(ctx context.Context, id string, deleteFiles bool) error {
	id = strings.ToLower(id)
	if !releasename.ValidInfoHash(id) {
		return errBadHash
	}
	_, err := q.call(ctx, http.MethodPost, "torrents/delete", url.Values{"hashes": {id}, "deleteFiles": {fmt.Sprint(deleteFiles)}})
	return err
}

type qbitSignIn struct {
	done   chan struct{}
	err    error
	gaveUp bool // the caller that sent it left or ran out of time
}

// signIn logs in with the user and password. A refused sign-in is remembered for a while and returned at once, to protect the address from a ban.
// A 403 means banned; a 200 with the word Fails. or a 401 means wrong credentials.
func (q *Qbittorrent) signIn(ctx context.Context) error {
	q.signInMu.Lock()
	if !q.refusedAt.IsZero() && time.Since(q.refusedAt) < qbitSignInPause {
		err := q.refusedErr
		q.signInMu.Unlock()
		return err
	}
	if call := q.signInCall; call != nil {
		q.signInMu.Unlock()
		select {
		case <-call.done:
			if call.gaveUp {
				return q.signIn(ctx) // that says nothing about qBittorrent
			}
			return call.err
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	call := &qbitSignIn{done: make(chan struct{})}
	q.signInCall = call
	q.signInMu.Unlock()

	err, pause := q.doSignIn(ctx)

	q.signInMu.Lock()
	switch pause {
	case 1:
		q.refusedAt, q.refusedErr = time.Time{}, nil
	case 2:
		q.refusedAt, q.refusedErr = time.Now(), err
	}
	call.err, call.gaveUp = err, err != nil && ctx.Err() != nil
	q.signInCall = nil
	close(call.done)
	q.signInMu.Unlock()
	return err
}

func (q *Qbittorrent) doSignIn(ctx context.Context) (error, int) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, q.base+"/api/v2/auth/login",
		strings.NewReader(url.Values{"username": {q.user}, "password": {q.pass}}.Encode()))
	if err != nil {
		return err, 0
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Referer", q.base)
	resp, err := q.http.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("qbittorrent auth/login: %w", err), 0
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	text := strings.TrimSpace(string(b))
	switch {
	case resp.StatusCode == http.StatusNoContent, resp.StatusCode == http.StatusOK && text != "Fails.":
		return nil, 1
	case resp.StatusCode == http.StatusForbidden:
		return ErrQbitBanned, 2
	case resp.StatusCode == http.StatusUnauthorized, resp.StatusCode == http.StatusOK:
		return ErrAuth, 2
	default:
		return fmt.Errorf("qbittorrent auth/login: %s", resp.Status), 0
	}
}

// call runs an API request and signs in again once if the session ended. A key that is refused is final.
func (q *Qbittorrent) call(ctx context.Context, method, path string, form url.Values, okCodes ...int) ([]byte, error) {
	b, err := q.do(ctx, method, path, form, okCodes...)
	if errors.Is(err, ErrAuth) && q.user != "" {
		if err := q.signIn(ctx); err != nil {
			return nil, err
		}
		return q.do(ctx, method, path, form, okCodes...)
	}
	if errors.Is(err, ErrAuth) && q.key != "" {
		return nil, ErrQbitKeyRefused
	}
	if errors.Is(err, ErrAuth) && q.user == "" {
		return nil, ErrQbitSignInNeeded
	}
	return b, err
}

// do runs a request and returns only the body.
func (q *Qbittorrent) do(ctx context.Context, method, path string, form url.Values, okCodes ...int) ([]byte, error) {
	_, b, err := q.doRaw(ctx, method, path, form, "", nil, okCodes...)
	return b, err
}

// callRaw is call for a ready-made body such as a file upload.
func (q *Qbittorrent) callRaw(ctx context.Context, path, ctype string, payload []byte, okCodes ...int) (int, []byte, error) {
	code, b, err := q.doRaw(ctx, http.MethodPost, path, nil, ctype, payload, okCodes...)
	if errors.Is(err, ErrAuth) && q.user != "" {
		if err := q.signIn(ctx); err != nil {
			return 0, nil, err
		}
		return q.doRaw(ctx, http.MethodPost, path, nil, ctype, payload, okCodes...)
	}
	if errors.Is(err, ErrAuth) && q.key != "" {
		return 0, nil, ErrQbitKeyRefused
	}
	if errors.Is(err, ErrAuth) && q.user == "" {
		return 0, nil, ErrQbitSignInNeeded
	}
	return code, b, err
}

// doRaw sends one request. okCodes are statuses the caller wants to read as answers. The Referer header is what qBittorrent's CSRF check wants when no key is used.
// Answers are capped so a broken or hostile server cannot fill memory. Torrent lists can be large, so they get a bigger cap.
func (q *Qbittorrent) doRaw(ctx context.Context, method, path string, form url.Values, ctype string, payload []byte, okCodes ...int) (int, []byte, error) {
	var body io.Reader
	u := q.base + "/api/v2/" + path
	if payload != nil {
		body = strings.NewReader(string(payload))
	} else if method == http.MethodGet && len(form) > 0 {
		u += "?" + form.Encode()
	} else if form != nil {
		body = strings.NewReader(form.Encode())
		ctype = "application/x-www-form-urlencoded"
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return 0, nil, err
	}
	if body != nil && ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	if q.key != "" {
		req.Header.Set("Authorization", "Bearer "+q.key)
	} else {
		req.Header.Set("Referer", q.base)
	}
	// Ask for a plain answer. Left unset, Go adds "Accept-Encoding: gzip" by
	// itself; a proxy in front of qBittorrent that also reads the answer
	// (qui's client proxy) then gets gzip it does not unpack, and logs a
	// parse error on every call.
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := q.http.Do(req)
	// A closed idle connection fails one GET with EOF; a GET is safe to send again.
	// A timeout is not retried, so a hung client is not waited on twice.
	var te interface{ Timeout() bool }
	if err != nil && method == http.MethodGet && ctx.Err() == nil && !(errors.As(err, &te) && te.Timeout()) {
		resp, err = q.http.Do(req.Clone(ctx))
	}
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return 0, nil, fmt.Errorf("qbittorrent %s: %w", path, err)
	}
	defer resp.Body.Close()
	// 8 MiB is plenty for small answers. The two list calls can reach 64 MiB on a big client.
	limit := int64(8 << 20)
	if path == "sync/maindata" || path == "torrents/info" {
		limit = 64 << 20
	}
	// With Accept-Encoding set by hand Go no longer unpacks gzip by itself.
	// A server that packs the answer anyway is still read, and the cap keeps
	// counting unpacked bytes. An empty answer marked gzip stays empty.
	var src io.Reader = resp.Body
	if strings.EqualFold(resp.Header.Get("Content-Encoding"), "gzip") {
		gz, err := gzip.NewReader(resp.Body)
		switch {
		case err == nil:
			defer gz.Close()
			src = gz
		case !errors.Is(err, io.EOF):
			return 0, nil, fmt.Errorf("qbittorrent %s: %w", path, err)
		}
	}
	b, _ := io.ReadAll(io.LimitReader(src, limit+1))
	if int64(len(b)) > limit {
		return 0, nil, fmt.Errorf("qbittorrent %s: %w", path, ErrTooLarge)
	}
	code := resp.StatusCode
	// rdt-client and other .NET stand-ins answer a lapsed session with an empty
	// Kestrel 403, the same as qBittorrent's own 403, so it signs in again.
	// Sonarr and its family answer 401 there, so they are still caught.
	kestrel403 := code == http.StatusForbidden && doctor.Who(resp.Header, b) == "kestrel"
	if code >= 400 && !kestrel403 {
		// Another app on the port is not a key or path problem.
		if e := doctor.Other(resp.Header, b, "qbittorrent"); e != nil {
			return code, nil, fmt.Errorf("qbittorrent %s: %w", path, e)
		}
	}
	switch {
	case code >= 200 && code < 300:
		return code, b, nil
	case code == http.StatusForbidden || code == http.StatusUnauthorized:
		return code, nil, ErrAuth
	}
	for _, c := range okCodes {
		if code == c {
			return code, b, nil
		}
	}
	if code == http.StatusNotFound {
		return code, nil, ErrNotFound
	}
	if e := doctor.Answer(code, b); e != nil {
		return code, nil, fmt.Errorf("qbittorrent %s: %w", path, e)
	}
	return code, nil, fmt.Errorf("qbittorrent %s: %s", path, resp.Status)
}

// qbitBefore52 reports whether a version string is older than 5.2. An unreadable version counts as new.
func qbitBefore52(v string) bool {
	var major, minor int
	if _, err := fmt.Sscanf(strings.TrimPrefix(strings.TrimSpace(v), "v"), "%d.%d", &major, &minor); err != nil {
		return false
	}
	return major < 5 || (major == 5 && minor < 2)
}

// job converts the row to a Job.
func (t qbitTorrent) job() Job { return jobFromTorrent(t) }

// jobFromTorrent converts a row to a Job. Negative numbers some clients send are clamped to 0. An ETA of 100 days or more is the client's "infinite" and becomes unknown.
func jobFromTorrent(t qbitTorrent) Job {
	eta := t.ETA
	if eta >= 8640000 || eta < 0 {
		eta = 0
	}
	state, save, detail := qbitState(t.State), t.SavePath, t.State
	if state == StateFinished && t.stillIncomplete() {
		save = t.DownloadPath
		if t.DoneOn > 0 && time.Since(time.Unix(t.DoneOn, 0)) < moveWait {
			// The client moves the data to the save folder next; import once it is there.
			state, detail = StateQueued, "moving"
		}
	}
	alt := strings.ToLower(t.InfohashV1)
	if alt == strings.ToLower(t.Hash) {
		alt = ""
	}
	return Job{ID: strings.ToLower(t.Hash), AltID: alt, Name: t.Name, Category: t.Category, Tags: splitTags(t.Tags), SavePath: save, ContentPath: t.ContentPath,
		Size: t.Size, Progress: t.Progress, Speed: t.DLSpeed, UpSpeed: max(t.UPSpeed, 0), Seeds: max(t.NumSeeds, 0), Peers: max(t.NumLeechs, 0), SeedsTotal: max(t.NumComplete, 0), PeersTotal: max(t.NumIncompl, 0), ETA: eta, State: state, Detail: detail,
		AddedAt: max(t.AddedOn, 0), Ratio: max(t.Ratio, 0), Limits: t.limits(),
		customShareRule: t.ShareMode != "" && t.ShareMode != "Default" || t.ShareAction != "" && t.ShareAction != "Default",
		DoneAt:          max(t.DoneOn, 0), QueuePos: max(t.QueuePos, 0), Tracker: HostOnly(t.Tracker), TrackerProblem: t.problem(),
		LimitDown: max(t.DLLimit, 0), LimitUp: max(t.UPLimit, 0),
		LastActivity: max(t.LastAct, 0), SeedingTime: max(t.SeedTime, 0), SeenComplete: max(t.SeenDone, 0), Uploaded: max(t.Uploaded, 0), TimeActive: max(t.TimeActive, 0), Availability: t.avail()}
}

// splitTags reads qBittorrent's "a, b" tag list; nil when there are none.
func splitTags(s string) []string {
	var out []string
	for _, v := range strings.Split(s, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// moveWait is how long a finished torrent may sit in the temporary folder
// before it is imported from there: past it the client is not moving it.
const moveWait = 15 * time.Minute

// stillIncomplete spots a finished torrent whose data still sits in the temporary folder, because the client has not moved it yet. Then the save path is the temporary one.
func (t qbitTorrent) stillIncomplete() bool {
	if t.DownloadPath == "" || t.ContentPath == "" || t.Progress < 1 {
		return false
	}
	clean := func(p string) string { return path.Clean(strings.ReplaceAll(p, `\`, "/")) }
	in := func(p, dir string) bool {
		p, dir = clean(p), clean(dir)
		return dir != "." && (p == dir || strings.HasPrefix(p, strings.TrimSuffix(dir, "/")+"/"))
	}
	if !in(t.ContentPath, t.DownloadPath) {
		return false
	}
	return !in(t.ContentPath, t.SavePath) || (in(t.DownloadPath, t.SavePath) && clean(t.DownloadPath) != clean(t.SavePath))
}

// qbitState maps qBittorrent's state words to ours. Errors and missing files count as paused so the user sees them, not as a failure that triggers a replacement. Any unknown word counts as downloading.
func qbitState(s string) string {
	switch s {
	case "error", "missingFiles", "unknown":
		return StatePaused
	case "uploading", "stalledUP", "pausedUP", "stoppedUP", "queuedUP", "checkingUP", "forcedUP":
		return StateFinished
	case "pausedDL", "stoppedDL":
		return StatePaused
	case "queuedDL", "checkingDL", "allocating", "checkingResumeData", "moving":
		return StateQueued
	}
	return StateDownloading
}

// info reads torrents/info with a filter.
func (q *Qbittorrent) info(ctx context.Context, f url.Values) ([]Job, error) {
	b, err := q.call(ctx, http.MethodGet, "torrents/info", f)
	if err != nil {
		return nil, err
	}
	var ts []qbitTorrent
	if err := json.Unmarshal(b, &ts); err != nil {
		return nil, fmt.Errorf("qbittorrent torrents/info: %w", err)
	}
	out := make([]Job, len(ts))
	for i, t := range ts {
		out[i] = jobFromTorrent(t)
	}
	q.settleAnnounce(ctx, ts, out)
	return out, nil
}
