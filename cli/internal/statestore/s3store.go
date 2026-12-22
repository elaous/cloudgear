package statestore

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/state"
)

const (
	StateChanged = "state changed remotely since it was read"
	StateDeleted = "state was deleted remotely since it was read"
)

// LockInfo is the content of state.lock, written as JSON with these keys in this order.
type LockInfo struct {
	ID      string
	Holder  string
	Command string
	Since   string
	PID     int
}

func (i *LockInfo) json() string {
	return jsonx.MarshalCompact(jsonx.Object{
		{Key: "id", Value: jsonx.String(i.ID)},
		{Key: "holder", Value: jsonx.String(i.Holder)},
		{Key: "command", Value: jsonx.String(i.Command)},
		{Key: "since", Value: jsonx.String(i.Since)},
		{Key: "pid", Value: jsonx.Number(fmt.Sprint(i.PID))},
	})
}

func parseLockInfo(text string) *LockInfo {
	v, err := jsonx.Parse(text)
	obj, ok := v.(jsonx.Object)
	if err != nil || !ok {
		return nil
	}
	str := func(key string) string {
		switch v := obj.MustGet(key).(type) {
		case jsonx.String:
			return string(v)
		case nil:
			return "undefined"
		}
		return jsonx.MarshalCompact(obj.MustGet(key))
	}
	info := &LockInfo{ID: str("id"), Holder: str("holder"), Command: str("command"), Since: str("since")}
	if n, ok := obj.MustGet("pid").(jsonx.Number); ok {
		fmt.Sscan(string(n), &info.PID)
	}
	return info
}

func DescribeLock(info *LockInfo) string {
	if info == nil {
		return "an unknown holder"
	}
	return fmt.Sprintf("%s since %s (command %s)", info.Holder, info.Since, info.Command)
}

type LockRequest struct{ Command string }

// Release removes the lock this run took. The context bounds the calls it makes.
type Release func(ctx context.Context) error

type S3Options struct {
	// CachePath is the local state.json mirrored from the bucket.
	CachePath string
	Warn      func(message string)
	Holder    string
	Debug     func(message string)
}

type S3Store struct {
	Location S3Location
	api      API
	options  S3Options

	// UnpushedLocalEntries is set when a local state holds entries the empty remote does not.
	UnpushedLocalEntries int

	known         bool
	lastLockID    string
	writeBackup   func(path, text string) error
	etag          string
	firstLoad     bool
	backedUp      string
	remoteMissing bool
}

func NewS3Store(location S3Location, api API, options S3Options) *S3Store {
	return &S3Store{Location: location, api: api, options: options, firstLoad: true, writeBackup: state.WriteFileAtomic}
}

func (s *S3Store) key(name string) string { return s.Location.Prefix + name }
func (s *S3Store) stateKey() string       { return s.key("state.json") }
func (s *S3Store) lockKey() string        { return s.key("state.lock") }
func (s *S3Store) endpointsKey() string   { return s.key("endpoints.json") }

func (s *S3Store) Describe() string { return "s3://" + s.Location.Bucket + "/" + s.Location.Prefix }

// Version is the ETag of the state last read or saved.
func (s *S3Store) Version() string { return s.etag }

func (s *S3Store) debug(message string) {
	if s.options.Debug != nil {
		s.options.Debug(message)
	}
}

func (s *S3Store) warn(message string) {
	if s.options.Warn != nil {
		s.options.Warn(message)
		return
	}
	fmt.Fprintf(os.Stderr, "warning: %s\n", message)
}

func sha256Hex(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

func (s *S3Store) Load(ctx context.Context, project, provider string) (*state.State, string, error) {
	remote, err := s.ReadRemote(ctx)
	if err != nil {
		return nil, "", err
	}
	if remote == nil {
		if err := s.checkLocalCopy(ctx, nil); err != nil {
			return nil, "", err
		}
		return state.New(project, provider), "", nil
	}
	st, err := state.Parse(remote.Text, s.Describe()+"state.json", project, provider)
	if err != nil {
		return nil, "", err
	}
	if err := s.checkLocalCopy(ctx, &remote.Text); err != nil {
		return nil, "", err
	}
	s.mirror(remote.Text, remote.ETag, "")
	return st, remote.ETag, nil
}

func (s *S3Store) Save(ctx context.Context, st *state.State) error {
	if !s.known {
		return errors.New("The remote state was not read before it was saved")
	}
	text := state.Serialize(st)
	etag, err := s.putState(ctx, text)
	if err != nil {
		return err
	}
	s.etag = etag
	s.debug("remote state saved")
	s.mirror(text, etag, "")
	return nil
}

func (s *S3Store) ReadRemote(ctx context.Context) (*Object, error) {
	object, err := s.get(ctx, s.stateKey())
	if err != nil {
		return nil, err
	}
	s.known = true
	s.etag = ""
	if object != nil {
		s.etag = object.ETag
	}
	return object, nil
}

// ReadEndpoints returns nil when the bucket has no endpoints.json.
func (s *S3Store) ReadEndpoints(ctx context.Context) (*string, error) {
	object, err := s.get(ctx, s.endpointsKey())
	if err != nil || object == nil {
		return nil, err
	}
	return &object.Text, nil
}

// SaveEndpoints writes endpoints.json, or removes it when json is nil.
func (s *S3Store) SaveEndpoints(ctx context.Context, json *string) error {
	if json == nil {
		return s.remove(ctx, s.endpointsKey(), Condition{})
	}
	_, err := s.put(ctx, s.endpointsKey(), *json, Condition{})
	return err
}

func defaultHolder() string {
	name := os.Getenv("USER")
	if name == "" {
		name = "unknown"
	}
	if u, err := user.Current(); err == nil && u.Username != "" {
		name = u.Username
	}
	host, _ := os.Hostname()
	return name + "@" + host
}

func newID() string {
	b := make([]byte, 16)
	_, _ = io.ReadFull(rand.Reader, b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b)
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// truncateUTF16 keeps the first n UTF-16 code units, like String.prototype.slice.
func truncateUTF16(s string, n int) string {
	units := utf16.Encode([]rune(s))
	if len(units) <= n {
		return s
	}
	return string(utf16.Decode(units[:n]))
}

func (s *S3Store) Lock(ctx context.Context, request LockRequest) (Release, error) {
	holder := s.options.Holder
	if holder == "" {
		holder = defaultHolder()
	}
	info := &LockInfo{
		ID:      newID(),
		Holder:  holder,
		Command: truncateUTF16(request.Command, 200),
		Since:   time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
		PID:     os.Getpid(),
	}
	s.lastLockID = info.ID
	if _, err := s.put(ctx, s.lockKey(), info.json(), Condition{IfNoneMatch: "*"}); err != nil {
		if !errors.Is(err, ErrPreconditionFailed) && !errors.Is(err, ErrConflict) {
			return nil, s.withHint(err, s.lockKey())
		}
		held, err := s.readLock(ctx)
		if err != nil {
			return nil, err
		}
		if held == nil {
			return nil, errors.New("The state lock changed while it was being taken; run the command again")
		}
		if held.info == nil || held.info.ID != info.ID {
			return nil, fmt.Errorf("state is locked by %s; if that run is dead, run cloudgear state unlock --force", DescribeLock(held.info))
		}
	}
	s.debug("lock taken")
	var mu sync.Mutex
	released := false
	return func(ctx context.Context) error {
		mu.Lock()
		defer mu.Unlock()
		if released {
			return nil
		}
		held, err := s.readLock(ctx)
		if err != nil {
			return err
		}
		released = true
		if held == nil {
			s.warn(fmt.Sprintf("the lock at %sstate.lock was already removed before this run released it", s.Describe()))
			return nil
		}
		if held.info == nil || held.info.ID != info.ID {
			s.warn(fmt.Sprintf("the lock at %sstate.lock is now held by %s; it was left alone", s.Describe(), DescribeLock(held.info)))
			return nil
		}
		if err := s.remove(ctx, s.lockKey(), Condition{IfMatch: held.etag}); err != nil {
			if errors.Is(err, ErrPreconditionFailed) || errors.Is(err, ErrNotFound) {
				s.warn(fmt.Sprintf("the lock at %sstate.lock changed while it was being released; it was left alone", s.Describe()))
				return nil
			}
			return err
		}
		s.debug("lock released")
		return nil
	}, nil
}

type heldLock struct {
	info *LockInfo
	etag string
}

func (s *S3Store) readLock(ctx context.Context) (*heldLock, error) {
	object, err := s.get(ctx, s.lockKey())
	if err != nil || object == nil {
		return nil, err
	}
	return &heldLock{info: parseLockInfo(object.Text), etag: object.ETag}, nil
}

// ForceUnlock removes the lock whoever holds it. It returns nil when there was none.
func (s *S3Store) ForceUnlock(ctx context.Context) (*LockInfo, error) {
	held, err := s.readLock(ctx)
	if err != nil || held == nil {
		return nil, err
	}
	if err := s.remove(ctx, s.lockKey(), Condition{IfMatch: held.etag}); err != nil {
		if errors.Is(err, ErrPreconditionFailed) {
			return nil, errors.New("The lock changed while it was being removed; check who holds it with cloudgear state show")
		}
		if !errors.Is(err, ErrNotFound) {
			return nil, err
		}
	}
	s.debug("lock removed")
	if held.info != nil {
		return held.info, nil
	}
	return &LockInfo{Holder: "unknown", Command: "unknown", Since: "unknown"}, nil
}

// Pull mirrors the remote state and endpoints into directory.
func (s *S3Store) Pull(ctx context.Context, directory string) (endpoints bool, err error) {
	remote, err := s.ReadRemote(ctx)
	if err != nil {
		return false, err
	}
	if remote == nil {
		return false, fmt.Errorf("No state at %sstate.json", s.Describe())
	}
	if err := s.checkLocalCopy(ctx, &remote.Text); err != nil {
		return false, err
	}
	s.mirror(remote.Text, remote.ETag, directory)
	text, err := s.ReadEndpoints(ctx)
	if err != nil {
		return false, err
	}
	file := filepath.Join(directory, "endpoints.json")
	if text == nil {
		_ = os.Remove(file)
		return false, nil
	}
	// Processes running as another user may read this file.
	return true, state.WriteSharedFileAtomic(file, *text)
}

func (s *S3Store) putState(ctx context.Context, text string) (string, error) {
	cond := Condition{IfNoneMatch: "*"}
	if s.etag != "" {
		cond = Condition{IfMatch: s.etag}
	}
	for attempt := 0; ; attempt++ {
		etag, err := s.put(ctx, s.stateKey(), text, cond)
		if err == nil {
			return etag, nil
		}
		conflict := errors.Is(err, ErrConflict)
		if conflict && attempt == 0 {
			continue
		}
		if errors.Is(err, ErrPreconditionFailed) || conflict {
			current, getErr := s.get(ctx, s.stateKey())
			if getErr != nil {
				return "", getErr
			}
			if current != nil && current.Text == text {
				return current.ETag, nil
			}
			return "", errors.New(StateChanged)
		}
		if errors.Is(err, ErrNotFound) && s.etag != "" {
			return "", errors.New(StateDeleted)
		}
		return "", s.withHint(err, s.stateKey())
	}
}

func (s *S3Store) put(ctx context.Context, key, text string, cond Condition) (string, error) {
	etag, err := s.api.Put(ctx, key, text, cond)
	if err != nil {
		return "", err
	}
	if etag == "" {
		return "", fmt.Errorf("The bucket returned no ETag for %s", key)
	}
	return etag, nil
}

func (s *S3Store) get(ctx context.Context, key string) (*Object, error) {
	object, err := s.api.Get(ctx, key)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, nil
		}
		return nil, s.withHint(err, key)
	}
	return object, nil
}

func (s *S3Store) remove(ctx context.Context, key string, cond Condition) error {
	return s.api.Delete(ctx, key, cond)
}

func (s *S3Store) withHint(err error, key string) error {
	if errors.Is(err, ErrNoSuchBucket) {
		return &hinted{message: fmt.Sprintf("The bucket %s does not exist; cloudgear does not create it", s.Location.Bucket), cause: err}
	}
	if !errors.Is(err, ErrAccessDenied) {
		return err
	}
	return &hinted{message: fmt.Sprintf("Access denied to s3://%s/%s: the credentials need s3:GetObject, s3:PutObject and s3:DeleteObject on the prefix, and s3:ListBucket on the bucket (plus kms:Decrypt and kms:GenerateDataKey when the bucket encrypts with a KMS key)", s.Location.Bucket, key), cause: err}
}

func readLocal(file string) (string, bool) {
	b, err := os.ReadFile(file)
	if err != nil {
		return "", false
	}
	return string(b), true
}

// sameState compares two states by content, ignoring layout.
func sameState(a, b string) bool {
	va, errA := jsonx.Parse(a)
	vb, errB := jsonx.Parse(b)
	if errA != nil || errB != nil {
		return a == b
	}
	return compact(va) == compact(vb)
}

func compact(v jsonx.Value) string {
	switch x := v.(type) {
	case jsonx.Object:
		parts := make([]string, len(x))
		for i, m := range x {
			parts[i] = jsonx.Marshal(jsonx.String(m.Key)) + ":" + compact(m.Value)
		}
		return "{" + strings.Join(parts, ",") + "}"
	case jsonx.Array:
		parts := make([]string, len(x))
		for i, e := range x {
			parts[i] = compact(e)
		}
		return "[" + strings.Join(parts, ",") + "]"
	}
	return jsonx.Marshal(v)
}

func entryCount(text string) int {
	v, err := jsonx.Parse(text)
	if err != nil {
		return 0
	}
	root, _ := v.(jsonx.Object)
	entries, _ := root.MustGet("entries").(jsonx.Object)
	return len(entries)
}

// cacheIntact is true when the file is exactly what this store last mirrored.
func (s *S3Store) cacheIntact(file string, local string, have bool) bool {
	marker := ReadRemoteMarker(filepath.Dir(file))
	return marker != nil && have && marker.Location == s.Describe() && marker.SHA256 == sha256Hex(local)
}

func (s *S3Store) checkLocalCopy(ctx context.Context, remoteText *string) error {
	s.remoteMissing = remoteText == nil
	if !s.firstLoad {
		return nil
	}
	s.firstLoad = false
	file := s.options.CachePath
	if file == "" {
		return nil
	}
	local, have := readLocal(file)
	if !have {
		return nil
	}
	name := file
	if cwd, err := os.Getwd(); err == nil {
		if rel, err := filepath.Rel(cwd, file); err == nil && rel != "" {
			name = rel
		}
	}
	intact := s.cacheIntact(file, local, have)
	if remoteText == nil {
		entries := entryCount(local)
		if entries == 0 {
			return nil
		}
		s.UnpushedLocalEntries = entries
		if intact {
			s.warn(fmt.Sprintf("%s holds no state any more, although %s was mirrored from it. Run `cloudgear state push` to restore it", s.Describe(), name))
		} else {
			s.warn(fmt.Sprintf("%s holds %d entries but %s holds no state, so the remote is treated as empty. To migrate the local state, run `cloudgear state push`", name, entries, s.Describe()))
		}
		return nil
	}
	if intact || sameState(local, *remoteText) {
		return nil
	}
	kept, err := s.backupLocal(file, local)
	if err != nil {
		return fmt.Errorf("%s differs from the remote state at %s and could not be backed up (%w); nothing was replaced", name, s.Describe(), err)
	}
	suffix := ""
	if kept != "" {
		suffix = fmt.Sprintf(" (kept as %s)", filepath.Base(kept))
	}
	s.warn(fmt.Sprintf("%s differs from the remote state at %s; the remote is used and the local copy is replaced%s. To migrate the local state instead, run `cloudgear state push --force`", name, s.Describe(), suffix))
	return nil
}

// backupLocal copies the local state aside; it returns "" when this exact copy was already kept.
func (s *S3Store) backupLocal(file, local string) (string, error) {
	digest := sha256Hex(local)
	if s.backedUp == digest {
		return "", nil
	}
	stamp := strings.NewReplacer("-", "", ":", "", ".", "").Replace(time.Now().UTC().Format("2006-01-02T15:04:05.000Z"))
	target := fmt.Sprintf("%s.pre-remote-%s", file, stamp)
	for n := 1; exists(target); n++ {
		target = fmt.Sprintf("%s.pre-remote-%s-%d", file, stamp, n)
	}
	if err := s.writeBackup(target, local); err != nil {
		return "", err
	}
	s.backedUp = digest
	return target, nil
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func (s *S3Store) mirror(text, etag, directory string) {
	file := s.options.CachePath
	if directory != "" {
		file = filepath.Join(directory, "state.json")
	}
	if file == "" {
		return
	}
	local, have := readLocal(file)
	if have && (!s.cacheIntact(file, local, have) || s.remoteMissing) && !sameState(local, text) {
		if _, err := s.backupLocal(file, local); err != nil {
			s.debug("local cache not written: " + err.Error())
			return
		}
	}
	s.remoteMissing = false
	if err := state.WriteFileAtomic(file, text); err != nil {
		s.debug("local cache not written: " + err.Error())
		return
	}
	if err := writeMarker(filepath.Dir(file), RemoteMarker{Location: s.Describe(), ETag: etag, SHA256: sha256Hex(text)}); err != nil {
		s.debug("local cache not written: " + err.Error())
	}
}

// hinted carries a message for people and the underlying error for errors.Is.
type hinted struct {
	message string
	cause   error
}

func (h *hinted) Error() string { return h.message }
func (h *hinted) Unwrap() error { return h.cause }
