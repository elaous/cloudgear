package statestore

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/state"
)

// MarkerFile records that a directory mirrors remote state.
const MarkerFile = "state.remote.json"

type RemoteMarker struct {
	Location string
	ETag     string
	SHA256   string
}

// ReadRemoteMarker returns nil when the directory has no marker, and an empty marker when it cannot be read.
func ReadRemoteMarker(dir string) *RemoteMarker {
	raw, err := os.ReadFile(filepath.Join(dir, MarkerFile))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return &RemoteMarker{}
	}
	v, err := jsonx.Parse(string(raw))
	if err != nil {
		return &RemoteMarker{}
	}
	if _, null := v.(jsonx.Null); null {
		return nil
	}
	obj, _ := v.(jsonx.Object)
	str := func(key string) string {
		s, _ := obj.MustGet(key).(jsonx.String)
		return string(s)
	}
	return &RemoteMarker{Location: str("location"), ETag: str("etag"), SHA256: str("sha256")}
}

func writeMarker(dir string, m RemoteMarker) error {
	text := jsonx.Marshal(jsonx.Object{
		{Key: "location", Value: jsonx.String(m.Location)},
		{Key: "etag", Value: jsonx.String(m.ETag)},
		{Key: "sha256", Value: jsonx.String(m.SHA256)},
	}) + "\n"
	return state.WriteFileAtomic(filepath.Join(dir, MarkerFile), text)
}

// LocalStore keeps the state in a file next to the project.
type LocalStore struct{ File string }

func (l LocalStore) assertNotRemote() error {
	dir := filepath.Dir(l.File)
	marker := ReadRemoteMarker(dir)
	if marker == nil {
		return nil
	}
	file := filepath.Join(dir, MarkerFile)
	if marker.Location != "" {
		return fmt.Errorf("this directory uses remote state at %s; pass --state %s or delete %s", marker.Location, marker.Location, file)
	}
	return fmt.Errorf("this directory uses remote state, but %s cannot be read; pass --state with its location or delete the file", file)
}

func (l LocalStore) Load(project, provider string) (*state.State, error) {
	if err := l.assertNotRemote(); err != nil {
		return nil, err
	}
	return state.Load(l.File, project, provider)
}

func (l LocalStore) Save(st *state.State) error {
	if err := l.assertNotRemote(); err != nil {
		return err
	}
	return state.Save(l.File, st)
}

func (l LocalStore) Describe() string { return l.File }
