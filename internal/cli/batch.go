package cli

import (
	"context"
	"fmt"
	"sync"

	"github.com/spachava753/gai/x/classifier"
)

type batchOutcome struct {
	item       batchItem
	resp       classifier.Response
	err        error
	isInputErr bool
}

// runBatch lazily streams items from reader, executes Classify with up to
// concurrency workers, and invokes emit in strict input order (0, 1, 2, ...).
//
// In concurrent mode, an in-flight window bounds memory even if an early item
// stalls. On early exit or context cancellation, runBatch cancels batchCtx and
// waits for all workers to finish without blocking on an open input stream.
func runBatch(
	ctx context.Context,
	ec execContext,
	reader *batchReader,
	questions []classifier.Question,
	concurrency int,
	continueOnError bool,
	emit func(batchOutcome) error,
) (hadError bool, hadRefusal bool, err error) {
	if concurrency < 1 {
		concurrency = 1
	}

	batchCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	// Sequential streaming path: zero extra goroutines, O(1) memory.
	if concurrency == 1 {
		for {
			if err := batchCtx.Err(); err != nil {
				return hadError, hadRefusal, err
			}
			item, ok, readErr := reader.Next()
			if readErr != nil {
				return hadError, hadRefusal, readErr
			}
			if !ok {
				return hadError, hadRefusal, nil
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
	}

	// Bounded concurrent worker pool with strict ordered emission.
	windowCap := concurrency * 2
	window := make(chan struct{}, windowCap)
	jobs := make(chan batchItem)
	results := make(chan batchOutcome, concurrency)

	var feederWG sync.WaitGroup
	var workerWG sync.WaitGroup

	// On any return path, cancel in-flight calls and wait for all workers so no
	// Classify call can race after runBatch returns. Do not block on feederWG
	// because reader.Next() may be blocked on an open stdin pipe.
	defer func() {
		cancel()
		workerWG.Wait()
	}()

	for range concurrency {
		workerWG.Add(1)
		go func() {
			defer workerWG.Done()
			for {
				select {
				case <-batchCtx.Done():
					return
				case item, ok := <-jobs:
					if !ok {
						return
					}
					resp, callErr := ec.classify(batchCtx, item.Input, questions)
					select {
					case results <- batchOutcome{item: item, resp: resp, err: callErr}:
					case <-batchCtx.Done():
						return
					}
				}
			}
		}()
	}

	// Feeder reads lazily under backpressure from the in-flight window.
	feederWG.Add(1)
	go func() {
		defer feederWG.Done()
		defer close(jobs)
		for {
			select {
			case window <- struct{}{}:
			case <-batchCtx.Done():
				return
			}
			item, ok, readErr := reader.Next()
			if readErr != nil {
				select {
				case results <- batchOutcome{item: item, err: readErr, isInputErr: true}:
				case <-batchCtx.Done():
				}
				return
			}
			if !ok {
				return
			}
			select {
			case jobs <- item:
			case <-batchCtx.Done():
				return
			}
		}
	}()

	// Close results only after both feeder and all workers have exited so the
	// feeder can never send an input error on a closed channel.
	go func() {
		feederWG.Wait()
		workerWG.Wait()
		close(results)
	}()

	pending := make(map[int]batchOutcome)
	nextIdx := 0

	for {
		var out batchOutcome
		var ok bool
		select {
		case <-batchCtx.Done():
			return hadError, hadRefusal, fmt.Errorf("cancelled: %w", ctx.Err())
		case out, ok = <-results:
			if !ok {
				if ctx.Err() != nil {
					return hadError, hadRefusal, fmt.Errorf("cancelled: %w", ctx.Err())
				}
				return hadError, hadRefusal, nil
			}
		}

		pending[out.item.Index] = out
		for {
			cur, ready := pending[nextIdx]
			if !ready {
				break
			}
			delete(pending, nextIdx)
			nextIdx++
			<-window

			if cur.isInputErr {
				return hadError, hadRefusal, cur.err
			}
			if cur.err != nil {
				hadError = true
				if !continueOnError {
					return true, hadRefusal, cur.err
				}
			} else if anyRefused(cur.resp.Answers) {
				hadRefusal = true
			}
			if emitErr := emit(cur); emitErr != nil {
				return hadError, hadRefusal, emitErr
			}
		}
	}
}

func anyRefused(answers []classifier.Answer) bool {
	for _, a := range answers {
		if a.Refused {
			return true
		}
	}
	return false
}
