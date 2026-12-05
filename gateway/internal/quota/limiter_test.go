package quota_test

import (
	"context"
	"testing"
	"time"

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

func TestSoftAllowWaitsInsteadOfHardReject(t *testing.T) {
	l := quota.New()
	if ok, _ := l.Allow("soft", 1); !ok {
		t.Fatal("seed")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	ok, waited, _ := l.SoftAllow(ctx, "soft", 1, 150*time.Millisecond)
	if ok {
		t.Fatal("soft allow should still fail when wait budget expires before window reset")
	}
	if !waited {
		t.Fatal("expected waited=true")
	}
	if time.Since(start) < 100*time.Millisecond {
		t.Fatal("expected soft wait delay")
	}
}
