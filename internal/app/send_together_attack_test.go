package app

import (
	"context"
	"sync"
	"testing"
)

// The same selection approved twice at once (two TUIs, a double key) is queued once.
func TestAttackSendTogetherTwiceAtOnce(t *testing.T) {
	t.Parallel()
	w, id, _ := asked2(t, "")
	sel := togetherSelection(w.sendTogether(t, id, ""))
	var wg sync.WaitGroup
	errs := make([]error, 2)
	start := make(chan struct{})
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, errs[i] = w.publish.ApproveAll(context.Background(), pubUser, sel)
		}()
	}
	close(start)
	wg.Wait()
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
		}
	}
	if ok != 1 {
		t.Errorf("approved %d times: %v", ok, errs)
	}
}
