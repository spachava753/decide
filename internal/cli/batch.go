package cli

import (
	"context"
	"fmt"
	"sync"

	"github.com/spachava753/gai/x/classifier"
)

type batchOutcome struct {
	item batchItem
	resp classifier.Response
	err  error
}

// runBatch executes Classify over items using up to concurrency workers,
// invoking emit in strict input order (0, 1, 2, ...).
//
// In fail-fast mode (continueOnError == false), the first error cancels
// remaining work and returns immediately.
func runBatch(
	ctx context.Context,
	ec execContext,
	items []batchItem,
	questions []classifier.Question,
	concurrency int,
	continueOnError bool,
	emit func(batchOutcome) error,
) (hadError bool, hadRefusal bool, err error) {
	if len(items) == 0 {
		return false, false, nil
	}
	if concurrency < 1 {
		concurrency = 1
	}
	if concurrency > len(items) {
		concurrency = len(items)
	}

	batchCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	// Fast path for sequential execution: avoids goroutine overhead and streams immediately.
	if concurrency == 1 {
		for _, item := range items {
			if err := batchCtx.Err(); err != nil {
				return hadError, hadRefusal, err
			}
			resp, callErr := ec.classify(batchCtx, item.Input, questions)
			if callErr != nil {
				hadError = true
				if !continueOnError {
					return true, hadRefusal, callErr
				}
			} else if anyRefused(resp.Answers) {
				hadRefusal = true
			}
			if emitErr := emit(batchOutcome{item: item, resp: resp, err: callErr}); emitErr != nil {
				return hadError, hadRefusal, emitErr
			}
		}
		return hadError, hadRefusal, nil
	}

	// Ordered concurrent worker pool.
	jobs := make(chan batchItem)
	results := make(chan batchOutcome, concurrency)

	var wg sync.WaitGroup
	for range concurrency {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for item := range jobs {
				if batchCtx.Err() != nil {
					return
				}
				resp, callErr := ec.classify(batchCtx, item.Input, questions)
				select {
				case results <- batchOutcome{item: item, resp: resp, err: callErr}:
				case <-batchCtx.Done():
					return
				}
			}
		}()
	}

	// Feed jobs in background.
	go func() {
		defer close(jobs)
		for _, item := range items {
			select {
			case jobs <- item:
			case <-batchCtx.Done():
				return
			}
		}
	}()

	// Close results once all workers finish.
	go func() {
		wg.Wait()
		close(results)
	}()

	pending := make(map[int]batchOutcome)
	nextIdx := 0

	for out := range results {
		pending[out.item.Index] = out
		for {
			cur, ok := pending[nextIdx]
			if !ok {
				break
			}
			delete(pending, nextIdx)
			nextIdx++

			if cur.err != nil {
				hadError = true
				if !continueOnError {
					cancel()
					// Drain remaining results cleanly in background by letting goroutines exit.
					return true, hadRefusal, cur.err
				}
			} else if anyRefused(cur.resp.Answers) {
				hadRefusal = true
			}
			if emitErr := emit(cur); emitErr != nil {
				cancel()
				return hadError, hadRefusal, emitErr
			}
		}
	}

	if nextIdx < len(items) && ctx.Err() != nil {
		return hadError, hadRefusal, fmt.Errorf("cancelled: %w", ctx.Err())
	}
	return hadError, hadRefusal, nil
}

func anyRefused(answers []classifier.Answer) bool {
	for _, a := range answers {
		if a.Refused {
			return true
		}
	}
	return false
}
