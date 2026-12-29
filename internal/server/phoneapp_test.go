package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The phone gets the newest build in parts; one that was replaced meanwhile is not mixed with it.
func TestPhoneApp(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	_, path := setUp(t)
	k := &device{}
	k.connect(t, path)
	defer k.Close()
	if r, err := k.Call(Call{Do: "phone-app"}); err != nil || r.App != nil {
		t.Fatalf("%+v %v", r, err)
	}
	os.MkdirAll(phoneAppDir(), 0o755)
	apk := bytes.Repeat([]byte("terminus"), 300_000)
	os.WriteFile(filepath.Join(phoneAppDir(), "terminus.apk"), apk, 0o644)
	os.WriteFile(filepath.Join(phoneAppDir(), "terminus.json"), []byte(`{"code":7,"version":"0.2"}`), 0o644)
	r, err := k.Call(Call{Do: "phone-app"})
	sum := sha256.Sum256(apk)
	if err != nil || r.App == nil || r.App.Code != 7 || r.App.Version != "0.2" || r.App.Size != int64(len(apk)) || r.App.SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("%+v %v", r, err)
	}
	var got []byte
	for int64(len(got)) < r.App.Size {
		p, err := k.Call(Call{Do: "phone-app-part", Key: r.App.SHA256, Past: int64(len(got))})
		if err != nil || len(p.Part.Data) == 0 {
			t.Fatal(p, err)
		}
		got = append(got, p.Part.Data...)
	}
	if !bytes.Equal(got, apk) {
		t.Error("not the same")
	}
	for _, at := range []int64{-1, r.App.Size + 1} {
		if _, err := k.Call(Call{Do: "phone-app-part", Key: r.App.SHA256, Past: at}); err == nil {
			t.Errorf("a part from %d", at)
		}
	}
	if _, err := k.Call(Call{Do: "phone-app-part", Key: "other"}); err == nil || !strings.Contains(err.Error(), "newer") {
		t.Error(err)
	}
}
