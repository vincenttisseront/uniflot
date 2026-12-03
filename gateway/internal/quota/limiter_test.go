package quota_test

import (
	"testing"

	"github.com/vincenttisseront/uniflot/gateway/internal/quota"
)

func TestLimiterRPM(t *testing.T) {
	l := quota.New()
	if ok, _ := l.Allow("k1", 2); !ok {
		t.Fatal("1st should pass")
	}
	if ok, _ := l.Allow("k1", 2); !ok {
		t.Fatal("2nd should pass")
	}
	ok, retry := l.Allow("k1", 2)
	if ok {
		t.Fatal("3rd should be rejected before upstream")
	}
	if retry < 1 {
		t.Fatalf("retry-after expected >=1, got %d", retry)
	}
	// Other key unaffected.
	if ok, _ := l.Allow("k2", 2); !ok {
		t.Fatal("other key should pass")
	}
	// Unlimited
	if ok, _ := l.Allow("k3", 0); !ok {
		t.Fatal("rpm 0 = unlimited")
	}
}
