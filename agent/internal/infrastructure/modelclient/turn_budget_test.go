package modelclient

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
)

type countingTransport struct{ n atomic.Int32 }

func (c *countingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	c.n.Add(1)
	return &http.Response{StatusCode: 200}, nil
}
func TestTurnBudgetSharedAcrossTransports(t *testing.T) {
	ctx, b := WithTurnBudget(context.Background(), 16)
	base := &countingTransport{}
	var wg sync.WaitGroup
	for i := range 35 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, _ := http.NewRequestWithContext(ctx, "GET", "http://offline.invalid", nil)
			_, err := (providerTransport{base, i%2 == 0}).RoundTrip(r)
			if err != nil && !errors.Is(err, ErrTurnBudget) {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	a, e := b.Counts()
	if a+e != 16 || base.n.Load() != 16 {
		t.Fatal(a, e, base.n.Load())
	}
}
