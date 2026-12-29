package server

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"terminus/internal/claude"
)

// The Android app gets its new versions from here, over the connection it has: android/publish.sh
// puts them in a folder. Android checks that a new one is signed by who signed the one before.

// PhoneApp is the newest build of the Android app that this computer has.
type PhoneApp struct {
	Code    int64  `json:"code"` // a newer one has a higher one
	Version string `json:"version"`
	Size    int64  `json:"size"`
	SHA256  string `json:"sha256"` // names it, too
}

const phoneAppPart = 1 << 20

func phoneAppDir() string { return filepath.Join(claude.DataHome(), "terminus", "android") }

var phoneAppKept struct {
	sync.Mutex
	app  *PhoneApp
	time time.Time // of the file it was made for
}

// phoneApp is nil if there is none.
func phoneApp() (*PhoneApp, error) {
	k := &phoneAppKept
	k.Lock()
	defer k.Unlock()
	f, err := os.Open(filepath.Join(phoneAppDir(), "terminus.apk"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	var a PhoneApp
	if !claude.ReadJSON(filepath.Join(phoneAppDir(), "terminus.json"), &a) {
		return nil, nil
	}
	if k.app != nil && k.time.Equal(st.ModTime()) && k.app.Size == st.Size() && k.app.Code == a.Code {
		return k.app, nil
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return nil, err
	}
	a.Size, a.SHA256 = st.Size(), hex.EncodeToString(h.Sum(nil))
	k.app, k.time = &a, st.ModTime()
	return &a, nil
}

// phoneAppData is a part of the build with this sum, from a place on.
func phoneAppData(sum string, at int64) (*Part, error) {
	a, err := phoneApp()
	if err != nil {
		return nil, err
	}
	if a == nil || a.SHA256 != sum {
		return nil, errors.New("There is a newer version now. Try again")
	}
	if at < 0 || at > a.Size {
		return nil, errors.New("Not a part of the app")
	}
	f, err := os.Open(filepath.Join(phoneAppDir(), "terminus.apk"))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data := make([]byte, min(phoneAppPart, a.Size-at))
	if _, err := f.ReadAt(data, at); err != nil {
		return nil, err
	}
	return &Part{At: at, Data: data}, nil
}
