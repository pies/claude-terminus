package running

import (
	"testing"
	"time"
)

func TestParseStat(t *testing.T) {
	line := "7 (a (b) c) S 3 7 7 0 -1 4194304 1 2 3 4 150 50 0 0 20 0 9 0 165220064 1000 200 1844"
	p := parseStat(7, line)
	if p == nil || p.name != "a (b) c" || p.parent != 3 || p.start != "165220064" || p.cpu != 2*time.Second {
		t.Errorf("%+v", p)
	}
	if parseStat(7, "7 (x) Z 3 7 7 0 -1 4194304 1 2 3 4 150 50 0 0 20 0 9 0 165220064 1000") != nil || parseStat(7, "") != nil {
		t.Error("one that has ended counts as running")
	}
}
