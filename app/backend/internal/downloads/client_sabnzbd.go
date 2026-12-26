package downloads

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/doctor"
)

// ErrNoCategory means the target category is missing in SABnzbd.
var ErrNoCategory = errors.New("the category does not exist in SABnzbd; add it there first (Config > Categories)")

var errSabNo = errors.New("sabnzbd said no")

// errNoMode means the address has no such API call; SAB-like apps lack some.
var errNoMode = errors.New("no API at this address")

var trailLink = regexp.MustCompile(`\s+-\s+https?://\S+$`)

// Sabnzbd is a Client for the SABnzbd HTTP API.
type Sabnzbd struct {
	base  string
	key   string
	http  *http.Client
	meter sabMeter
	now   func() time.Time // nil is time.Now
	// noStatsAt is when server_stats last answered 404, in Unix seconds; 0
	// while it answers. SAB-like apps such as Decypharr have no such call.
	noStatsAt atomic.Int64
}

// sabStatsRetry is how long a client without server_stats is not asked for
// it again.
const sabStatsRetry = 10 * time.Minute

type sabQueue struct {
	Queue struct {
		Paused   bool   `json:"paused"`
		Status   string `json:"status"`
		KBPerSec string `json:"kbpersec"`
		Slots    []struct {
			ID         string `json:"nzo_id"`
			Filename   string `json:"filename"`
			Cat        string `json:"cat"`
			MB         string `json:"mb"`
			MBLeft     string `json:"mbleft"`
			Percentage string `json:"percentage"`
			Status     string `json:"status"`
			Priority   string `json:"priority"`
			TimeLeft   string `json:"timeleft"`
			AvgAge     string `json:"avg_age"`
		} `json:"slots"`
	} `json:"queue"`
}

type sabHistory struct {
	History struct {
		Slots      []sabHistorySlot `json:"slots"`
		LastUpdate json.RawMessage  `json:"last_history_update"`
	} `json:"history"`
}

type sabHistorySlot struct {
	ID          string `json:"nzo_id"`
	Name        string `json:"name"`
	Category    string `json:"category"`
	Bytes       int64  `json:"bytes"`
	Status      string `json:"status"`
	FailMessage string `json:"fail_message"`
	Storage     string `json:"storage"`
	Completed   int64  `json:"completed"`
	TimeAdded   int64  `json:"time_added"`
	StageLog    []struct {
		Name    string   `json:"name"`
		Actions []string `json:"actions"`
	} `json:"stage_log"`
}

// NewSabnzbd returns a client for the SABnzbd at base, using key and h.
func NewSabnzbd(base, key string, h *http.Client) *Sabnzbd {
	if h == nil {
		h = &http.Client{Timeout: clientTimeout}
	}
	return &Sabnzbd{base: strings.TrimRight(base, "/"), key: strings.TrimSpace(key), http: h}
}

// Health reports whether SABnzbd answers and accepts the key.
func (s *Sabnzbd) Health(ctx context.Context) (Health, error) {
	// SABnzbd answers version without a key, but SAB-like apps want it on
	// every call, and SABnzbd does not mind it.
	b, err := s.call(ctx, "version", nil, true)
	if err != nil {
		return Health{}, err
	}
	var v struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(b, &v); err != nil || v.Version == "" {
		return Health{}, doctor.Mark(doctor.WrongApp, errors.New("the address answered, but not like SABnzbd"))
	}
	if _, err := s.call(ctx, "queue", url.Values{"limit": {"1"}}, true); err != nil {
		return Health{}, err
	}
	return Health{Version: v.Version, At: time.Now().UTC()}, nil
}

// HasCategory reports whether cat exists in SABnzbd.
func (s *Sabnzbd) HasCategory(ctx context.Context, cat string) (bool, error) {
	b, err := s.call(ctx, "get_cats", nil, true)
	if errors.Is(err, errNoMode) {
		return true, nil // a SAB-like app with no category list; let the add decide
	}
	if err != nil {
		return false, err
	}
	cats, err := sabCategories(b)
	if err != nil {
		return false, err
	}
	return hasCategory(cats, cat), nil
}

// sabCategories reads a category list: SABnzbd's {"categories": [names]},
// or the {"name": ...} objects and bare lists SAB-like apps such as
// Decypharr send. Any other answer is an error, as before.
func sabCategories(b []byte) ([]string, error) {
	raw := json.RawMessage(b)
	if t := bytes.TrimSpace(b); len(t) == 0 || t[0] != '[' {
		var wrapped struct {
			Categories json.RawMessage `json:"categories"`
		}
		if err := json.Unmarshal(b, &wrapped); err != nil || len(wrapped.Categories) == 0 {
			return nil, fmt.Errorf("sabnzbd get_cats: no category list in the answer")
		}
		raw = wrapped.Categories
	}
	var names []string
	if json.Unmarshal(raw, &names) == nil {
		return names, nil
	}
	var objs []struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(raw, &objs); err != nil {
		return nil, fmt.Errorf("sabnzbd get_cats: %w", err)
	}
	out := []string{}
	for _, o := range objs {
		if o.Name != "" {
			out = append(out, o.Name)
		}
	}
	return out, nil
}

// finishedFolders tells where SABnzbd puts finished jobs, as it sees them: its
// completed folder (a full path in fullstatus, while its settings may hold a
// relative one), then each of cats' folder that is a full path of its own.
// Other category folders sit inside the completed one.
func (s *Sabnzbd) finishedFolders(ctx context.Context, cats []string) ([]string, error) {
	b, err := s.call(ctx, "fullstatus", url.Values{"skip_dashboard": {"1"}}, true)
	if err != nil {
		return nil, err
	}
	var st struct {
		Status map[string]json.RawMessage `json:"status"`
	}
	if err := json.Unmarshal(b, &st); err != nil {
		return nil, fmt.Errorf("sabnzbd fullstatus: %w", err)
	}
	var out []string
	var done string
	if json.Unmarshal(st.Status["completedir"], &done) == nil && strings.TrimSpace(done) != "" {
		out = append(out, strings.TrimSpace(done))
	}
	b, err = s.call(ctx, "get_config", url.Values{"section": {"categories"}}, true)
	if err != nil {
		return out, nil // the completed folder alone still helps
	}
	var c struct {
		Config struct {
			Categories []struct {
				Name string `json:"name"`
				Dir  string `json:"dir"`
			} `json:"categories"`
		} `json:"config"`
	}
	if json.Unmarshal(b, &c) != nil {
		return out, nil
	}
	for _, x := range c.Config.Categories {
		// A trailing * only says SABnzbd adds no job folder.
		if dir := strings.TrimSuffix(strings.TrimSpace(x.Dir), "*"); hasCategory(cats, x.Name) && absPath(dir) {
			out = append(out, dir)
		}
	}
	return out, nil
}

// Add queues an NZB and returns its job id.
func (s *Sabnzbd) Add(ctx context.Context, r AddRequest) (string, error) {
	if r.Category != "" && r.Category != "*" {
		ok, err := s.HasCategory(ctx, r.Category)
		if err != nil {
			return "", err
		}
		if !ok {
			return "", fmt.Errorf("%w (%s)", ErrNoCategory, r.Category)
		}
	}
	if r.Name != "" {
		jobs, err := s.List(ctx, r.Category)
		if err != nil {
			return "", err
		}
		for _, j := range jobs {
			if strings.EqualFold(j.Name, r.Name) && j.State != StateFailed && !r.Skip[j.ID] {
				return j.ID, nil
			}
		}
	}
	q := url.Values{}
	if r.Category != "" {
		q.Set("cat", r.Category)
	}
	if r.Name != "" {
		q.Set("nzbname", r.Name)
	}
	var b []byte
	var err error
	if len(r.File) > 0 {
		name := "release.nzb"
		if r.Name != "" {
			name = safeFileName(r.Name) + ".nzb"
		}
		b, err = s.callFile(ctx, "addfile", q, name, r.File)
		if errors.Is(err, errSabNo) {
			if why := s.refusal(ctx, name); why != "" {
				err = fmt.Errorf("%w: %s", errSabNo, why)
			}
			// SABnzbd says the same no for a full disk, a script or a duplicate it
			// discards, so it is final only for an NZB that is broken here too.
			if broken, _ := checkNZB(r.File); broken != "" {
				return "", releaseRefused{err.Error()}
			}
		}
	} else {
		q.Set("name", r.URL)
		b, err = s.call(ctx, "addurl", q, true)
		if errors.Is(err, errNoMode) {
			// Some SAB-like apps take only the file, not its address.
			if r.File, err = readNZBFor(ctx, r); err == nil {
				return s.Add(ctx, r)
			}
		}
	}
	if err != nil {
		return "", err
	}
	var out struct {
		IDs []string `json:"nzo_ids"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return "", fmt.Errorf("sabnzbd addurl: %w", err)
	}
	if len(out.IDs) == 0 || out.IDs[0] == "" {
		return "", errors.New("sabnzbd refused the NZB")
	}
	return out.IDs[0], nil
}

// readNZBFor reads a Release's NZB from its Source, under the Source's network rule.
func readNZBFor(ctx context.Context, r AddRequest) ([]byte, error) {
	b, _, err := fetchGrabLink(ctx, r.URL, sabMaxNZB, nil, sourceLocalHost(r.SourceURL, r.AllowLocal))
	if err != nil {
		return nil, err
	}
	b = gunzipNZB(b, sabMaxNZB)
	warn, err := checkNZB(b)
	if err != nil {
		return nil, err
	}
	if warn != "" {
		b, _ = repairNZB(b)
	}
	if len(b) == 0 {
		return nil, notAnNZB{msg: "the Source gave no NZB"}
	}
	return b, nil
}

// refusal is SABnzbd's own warning about the uploaded file, "" when it has
// none: addfile answers a bad NZB with no reason at all.
func (s *Sabnzbd) refusal(ctx context.Context, file string) string {
	b, err := s.call(ctx, "warnings", nil, true)
	if err != nil {
		return ""
	}
	var w struct {
		Warnings []struct {
			Text string `json:"text"`
		} `json:"warnings"`
	}
	if json.Unmarshal(b, &w) != nil {
		return ""
	}
	for i := len(w.Warnings) - 1; i >= 0; i-- { // newest last
		text, _, _ := strings.Cut(html.UnescapeString(w.Warnings[i].Text), "\n")
		if strings.Contains(text, file) {
			return cleanLine(text)
		}
	}
	return ""
}

// List returns the jobs in category.
func (s *Sabnzbd) List(ctx context.Context, category string) ([]Job, error) {
	q := url.Values{"start": {"0"}, "limit": {"0"}}
	if category != "" {
		q.Set("category", category)
	}
	return s.jobs(ctx, q)
}

// Get returns the job with the given id.
func (s *Sabnzbd) Get(ctx context.Context, id string) (Job, error) {
	js, err := s.jobs(ctx, url.Values{"start": {"0"}, "limit": {"0"}, "nzo_ids": {id}})
	if err != nil {
		return Job{}, err
	}
	for _, j := range js {
		if j.ID == id {
			return j, nil
		}
	}
	return Job{}, ErrNotFound
}

// Remove deletes the job, and its files when deleteFiles is set.
func (s *Sabnzbd) Remove(ctx context.Context, id string, deleteFiles bool) error {
	del := "0"
	if deleteFiles {
		del = "1"
	}
	_, qerr := s.call(ctx, "queue", url.Values{"name": {"delete"}, "value": {id}, "del_files": {del}}, true)
	if qerr != nil && !errors.Is(qerr, errSabNo) {
		if s.jobGone(ctx, id, qerr) {
			return ErrNotFound
		}
		return qerr
	}
	_, herr := s.call(ctx, "history", url.Values{"name": {"delete"}, "value": {id}, "del_files": {del}, "archive": {"0"}}, true)
	if herr != nil && !errors.Is(herr, errSabNo) && !s.jobGone(ctx, id, herr) {
		return herr
	}
	if qerr != nil && herr != nil {
		return ErrNotFound
	}
	return nil
}

// jobGone reports whether a delete failed with err only because the job is
// not there. Decypharr has one list for queue and history, so the first delete
// takes the job and the next one is answered with a 500.
func (s *Sabnzbd) jobGone(ctx context.Context, id string, err error) bool {
	if unreachable(err) {
		return false
	}
	_, err = s.Get(ctx, id)
	return errors.Is(err, ErrNotFound)
}

func (s *Sabnzbd) call(ctx context.Context, mode string, q url.Values, keyed bool) ([]byte, error) {
	if q == nil {
		q = url.Values{}
	}
	q.Set("mode", mode)
	q.Set("output", "json")
	if keyed {
		q.Set("apikey", s.key)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.base+"/api?"+q.Encode(), nil)
	if err != nil {
		return nil, fmt.Errorf("sabnzbd %s: bad address", mode)
	}
	return s.do(req, mode)
}

func (s *Sabnzbd) callFile(ctx context.Context, mode string, q url.Values, file string, data []byte) ([]byte, error) {
	q.Set("mode", mode)
	q.Set("output", "json")
	q.Set("apikey", s.key)
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	w, err := mw.CreateFormFile("name", file)
	if err != nil {
		return nil, err
	}
	_, _ = w.Write(data)
	_ = mw.Close()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.base+"/api?"+q.Encode(), &body)
	if err != nil {
		return nil, fmt.Errorf("sabnzbd %s: bad address", mode)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return s.do(req, mode)
}

func (s *Sabnzbd) do(req *http.Request, mode string) ([]byte, error) {
	resp, err := s.http.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return nil, fmt.Errorf("sabnzbd %s: %w", mode, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode >= 400 {
		if e := doctor.Other(resp.Header, b, "sabnzbd"); e != nil {
			return nil, fmt.Errorf("sabnzbd %s: %w", mode, e)
		}
	}
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusUnauthorized {
		line := strings.TrimSpace(string(b))
		if line == "" || strings.Contains(line, "API Key") || strings.Contains(line, "Not Authorised") {
			return nil, ErrAuth
		}
		switch {
		case strings.Contains(line, "Hostname verification"):
			return nil, errors.New("sabnzbd refused the call: Hostname verification failed (add this address to its host_whitelist)")
		case strings.Contains(line, "External internet access denied"):
			return nil, errors.New("sabnzbd refused the call: it does not allow outside access from here")
		}
		return nil, fmt.Errorf("sabnzbd refused the call (%s)", resp.Status)
	}
	// RundfunkArr says it with a 400 and {"error":"Invalid mode"}.
	// Decypharr replies with 405 for addurl but still accepts addfile.
	if resp.StatusCode == http.StatusNotFound ||
		mode == "addurl" && resp.StatusCode == http.StatusMethodNotAllowed ||
		resp.StatusCode == http.StatusBadRequest && bytes.Contains(bytes.ToLower(b), []byte("invalid mode")) {
		return nil, fmt.Errorf("sabnzbd %s: %w", mode, errNoMode)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		if e := doctor.Answer(resp.StatusCode, b); e != nil {
			return nil, fmt.Errorf("sabnzbd %s: %w", mode, e)
		}
		return nil, fmt.Errorf("sabnzbd %s: %s", mode, resp.Status)
	}
	var st struct {
		Status *bool  `json:"status"`
		Error  string `json:"error"`
	}
	if json.Unmarshal(b, &st) == nil && st.Status != nil && !*st.Status {
		if st.Error == "" {
			return nil, errSabNo
		}
		if strings.Contains(st.Error, "API Key") {
			return nil, ErrAuth
		}
		return nil, fmt.Errorf("sabnzbd %s: %s", mode, firstLine(st.Error))
	}
	return b, nil
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

func (x sabHistorySlot) job() Job {
	j := Job{ID: x.ID, Name: x.Name, Category: x.Category, Size: x.Bytes, Detail: x.Status, AddedAt: x.TimeAdded}
	switch x.Status {
	case "Completed":
		j.State, j.Progress = StateFinished, 1
		j.DoneAt = x.Completed
		j.ContentPath = jobFolder(x.Storage, x.Name)
		j.SavePath = parentDir(j.ContentPath)
	case "Failed":
		j.State, j.Progress = StateFailed, 0
		if m := x.failReason(); m != "" {
			j.Detail = m
		}
	default:
		j.State, j.Progress = StateDownloading, 1
	}
	return j
}

func (x sabHistorySlot) failReason() string {
	m := x.FailMessage
	if m == "" || strings.HasPrefix(strings.TrimSpace(m), "Aborted, cannot be completed") {
		for i := len(x.StageLog) - 1; i >= 0; i-- {
			st := x.StageLog[i]
			if st.Name != "Download" && st.Name != "Verify" && st.Name != "Repair" {
				continue
			}
			for k := len(st.Actions) - 1; k >= 0; k-- {
				if a := strings.TrimSpace(st.Actions[k]); a != "" && !strings.HasPrefix(a, "Aborted") {
					m = a
					i = -1
					break
				}
			}
		}
	}
	return trailLink.ReplaceAllString(cleanLine(m), "")
}

func num(s string) float64 {
	f, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return f
}

func clock(s string) int64 {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) < 3 || len(parts) > 4 {
		return 0
	}
	mult := []int64{1, 60, 3600, 86400}
	var total int64
	for i := range parts {
		n, err := strconv.ParseInt(parts[len(parts)-1-i], 10, 64)
		if err != nil || n < 0 {
			return 0
		}
		total += n * mult[i]
	}
	return total
}

func sabQueueState(s string) string {
	switch s {
	case "Paused":
		return StatePaused
	case "Queued", "Grabbing", "Fetching", "Propagating", "Checking":
		return StateQueued
	}
	return StateDownloading
}

// jobFolder is the job's own folder when SABnzbd names a folder or file
// inside it as the job's place (a pack unpacked into one folder per episode):
// the nearest folder above named like the job. Otherwise storage as given.
func jobFolder(storage, name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return storage
	}
	p := strings.TrimRight(storage, `/\`)
	for {
		i := strings.LastIndexAny(p, `/\`)
		if i <= 0 {
			return storage
		}
		if strings.EqualFold(p[i+1:], name) {
			return p
		}
		p = p[:i]
	}
}

func parentDir(p string) string {
	p = strings.TrimRight(p, `/\`)
	if i := strings.LastIndexAny(p, `/\`); i > 0 {
		return p[:i]
	}
	return p
}

func (s *Sabnzbd) jobs(ctx context.Context, q url.Values) ([]Job, error) {
	// The queue is always read whole: which job is at the head, and so which
	// one is really downloading, is only known from the whole queue. The
	// category and id filters are applied here afterwards.
	wq := url.Values{}
	for k, v := range q {
		if k != "category" && k != "nzo_ids" {
			wq[k] = v
		}
	}
	b, err := s.call(ctx, "queue", wq, true)
	if err != nil {
		return nil, err
	}
	var qu sabQueue
	if err := json.Unmarshal(b, &qu); err != nil {
		return nil, fmt.Errorf("sabnzbd queue: %w", err)
	}
	var out []Job
	paused := sabQueuePaused(qu.Queue.Paused, qu.Queue.Status)
	for _, x := range qu.Queue.Slots {
		mb, left := num(x.MB), num(x.MBLeft)
		p := num(x.Percentage) / 100
		if mb > 0 {
			p = (mb - left) / mb
		}
		j := Job{ID: x.ID, Name: x.Filename, Category: x.Cat, Size: int64(mb * 1024 * 1024), Progress: min(max(p, 0), 1),
			ETA: clock(x.TimeLeft), State: sabSlotState(x.Status, x.Priority, paused), Detail: x.Status, PostedAt: sabPostedAt(x.AvgAge, time.Now())}
		out = append(out, j)
	}
	sabFinalizeQueue(out, &s.meter, s.clock(), int64(num(qu.Queue.KBPerSec)*1024))
	out = sabKeep(out, q.Get("category"), q.Get("nzo_ids"))
	hq := url.Values{"start": {"0"}, "limit": {"200"}}
	for _, k := range []string{"category", "nzo_ids"} {
		if v := q.Get(k); v != "" {
			hq.Set(k, v)
		}
	}
	b, err = s.call(ctx, "history", hq, true)
	if err != nil {
		return nil, err
	}
	var hi sabHistory
	if err := json.Unmarshal(b, &hi); err != nil {
		return nil, fmt.Errorf("sabnzbd history: %w", err)
	}
	for _, x := range hi.History.Slots {
		out = append(out, x.job())
	}
	return out, nil
}

func sabPostedAt(age string, now time.Time) int64 {
	age = strings.TrimSpace(age)
	if len(age) < 2 {
		return 0
	}
	n, err := strconv.Atoi(age[:len(age)-1])
	if err != nil || n < 0 {
		return 0
	}
	var unit time.Duration
	switch age[len(age)-1] {
	case 'd':
		unit = 24 * time.Hour
	case 'h':
		unit = time.Hour
	case 'm':
		unit = time.Minute
	default:
		return 0
	}
	return now.Add(-time.Duration(n) * unit).Truncate(unit).Unix()
}
