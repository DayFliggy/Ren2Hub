package common

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestConsumeCodeWithKeyConcurrentSingleSuccess(t *testing.T) {
	const (
		key     = "concurrent-reset@example.test"
		purpose = PasswordResetPurpose
		code    = "single-use-reset-token"
		workers = 16
	)
	RegisterVerificationCodeWithKey(key, code, purpose)
	t.Cleanup(func() { DeleteKey(key, purpose) })

	if ConsumeCodeWithKey(key, "wrong-token", purpose) {
		t.Fatal("wrong token must not consume the registered code")
	}

	start := make(chan struct{})
	var succeeded atomic.Int32
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if ConsumeCodeWithKey(key, code, purpose) {
				succeeded.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()

	if got := succeeded.Load(); got != 1 {
		t.Fatalf("expected exactly 1 concurrent consumer to succeed, got %d", got)
	}
	if VerifyCodeWithKey(key, code, purpose) {
		t.Fatal("consumed token must no longer verify")
	}
}

func TestConsumeCodeWithKeyRejectsExpiredAndCleansUp(t *testing.T) {
	const (
		key     = "expired-reset@example.test"
		purpose = PasswordResetPurpose
		code    = "expired-reset-token"
	)
	RegisterVerificationCodeWithKey(key, code, purpose)
	t.Cleanup(func() { DeleteKey(key, purpose) })

	verificationMutex.Lock()
	entry := verificationMap[purpose+key]
	entry.time = time.Now().Add(-time.Duration(VerificationValidMinutes+1) * time.Minute)
	verificationMap[purpose+key] = entry
	verificationMutex.Unlock()

	if ConsumeCodeWithKey(key, code, purpose) {
		t.Fatal("expired token must be rejected")
	}
	verificationMutex.Lock()
	_, stillPresent := verificationMap[purpose+key]
	verificationMutex.Unlock()
	if stillPresent {
		t.Fatal("expired token must be evicted on consume attempt")
	}
}
