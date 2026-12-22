// Package work owns one serial local dispatcher and ledger. Local batches yield
// between turns; externally waiting copy/provider phases have bounded ownership
// and are collected by that same dispatcher through shutdown.
package work

import (
	"context"
	"encoding/json"
	"errors"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	"time"
)

type Processor interface {
	Process(context.Context, string) error
}
type Maintenance interface {
	Processor
	Sweep(context.Context) (bool, error)
}

// Clock supplies wall-clock readings, tickers, and timers for work loops.
// A nil Clock defaults to real time.
type Clock interface {
	Now() time.Time
	NewTicker(d time.Duration) (<-chan time.Time, func())
	After(d time.Duration) <-chan time.Time
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }
func (realClock) NewTicker(d time.Duration) (<-chan time.Time, func()) {
	t := time.NewTicker(d)
	return t.C, t.Stop
}
func (realClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

func clockOrDefault(c Clock) Clock {
	if c != nil {
		return c
	}
	return realClock{}
}

type Dispatcher struct {
	Store        app.Store
	Imports      Processor
	Derived      Maintenance
	Purge        *Purger
	Retention    Processor
	Copies       Processor
	Provider     Processor
	Scans        Processor
	Clock        Clock
	PollInterval time.Duration
}

func (d Dispatcher) Run(ctx context.Context) (result error) {
	// Optional only for the copy adapter. Existing import/derived/purge routing
	// remains serial; the dispatcher owns the one copy phase through shutdown.
	phases, _ := d.Copies.(interface {
		PollCopy(context.Context) error
		StopCopies() error
	})
	if phases != nil {
		defer func() { result = errors.Join(result, phases.StopCopies()) }()
	}
	providerPhases, _ := d.Provider.(interface {
		ScheduleProvider(context.Context, string) error
		PollProvider(context.Context) error
		StopProviders() error
	})
	if providerPhases != nil {
		defer func() { result = errors.Join(result, providerPhases.StopProviders()) }()
	}
	schedulePhases, _ := d.Scans.(interface {
		PollSchedules(context.Context) error
		StopSchedules() error
	})
	deadlinePhases, _ := d.Scans.(interface {
		PollScanDeadlines(context.Context) error
	})
	if schedulePhases != nil {
		defer func() { result = errors.Join(result, schedulePhases.StopSchedules()) }()
	}
	retentionPhases, _ := d.Retention.(interface {
		PollRetention(context.Context) error
		PollCommittedRetirements(context.Context) error
		StopRetention() error
	})
	retentionScheduler, _ := d.Retention.(interface {
		ScheduleRetention(context.Context, string) error
		ScheduleCommittedRetirements(context.Context) error
		ScheduleRetentionPoll(context.Context) error
	})
	if retentionPhases != nil {
		defer func() { result = errors.Join(result, retentionPhases.StopRetention()) }()
	}
	pollInterval := d.PollInterval
	if pollInterval <= 0 {
		pollInterval = 50 * time.Millisecond
	}
	tickCh, stopTick := clockOrDefault(d.Clock).NewTicker(pollInterval)
	defer stopTick()
	swept := false
	for {
		if ctx.Err() != nil {
			return nil
		}
		if phases != nil {
			if err := phases.PollCopy(ctx); err != nil {
				if ctx.Err() != nil {
					return nil
				}
				return err
			}
		}
		if providerPhases != nil {
			if err := providerPhases.PollProvider(ctx); err != nil {
				return err
			}
		}
		if schedulePhases != nil {
			if err := schedulePhases.PollSchedules(ctx); err != nil {
				if ctx.Err() != nil {
					return nil
				}
				return err
			}
		}
		if deadlinePhases != nil {
			if err := deadlinePhases.PollScanDeadlines(ctx); err != nil {
				if ctx.Err() != nil {
					return nil
				}
				return err
			}
		}
		if retentionPhases != nil {
			if retentionScheduler != nil {
				if err := retentionScheduler.ScheduleCommittedRetirements(ctx); err != nil {
					if ctx.Err() != nil {
						return nil
					}
					return err
				}
			} else if err := retentionPhases.PollCommittedRetirements(ctx); err != nil {
				if ctx.Err() != nil {
					return nil
				}
				return err
			}
		}
		if !swept && d.Derived != nil {
			var err error
			swept, err = d.Derived.Sweep(ctx)
			if err != nil {
				if ctx.Err() != nil {
					return nil
				}
				return err
			}
		}
		var jobs []domain.Job
		err := d.Store.Write(ctx, func(tx app.WriteTx) error { var err error; jobs, err = tx.WorkJobs(64); return err })
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		for _, j := range jobs {
			if ctx.Err() != nil {
				return nil
			}
			if domain.ProviderJob(j.Kind) {
				if providerPhases != nil {
					_ = providerPhases.ScheduleProvider(ctx, j.ID)
				} else if d.Provider != nil {
					_ = d.Provider.Process(ctx, j.ID)
				}
			} else if (j.Kind == "backup" || j.Kind == "export") && d.Copies != nil {
				_ = d.Copies.Process(ctx, j.ID)
			} else if j.Kind == "lifecycle" {
				var lScope struct {
					LifecycleKind string `json:"lifecycle_kind"`
				}
				if json.Unmarshal(j.Scope, &lScope) == nil && lScope.LifecycleKind == "retention_sweep" {
					if retentionScheduler != nil {
						_ = retentionScheduler.ScheduleRetention(ctx, j.ID)
					} else if d.Retention != nil {
						_ = d.Retention.Process(ctx, j.ID)
					}
				} else if d.Purge != nil {
					_ = d.Purge.Process(ctx, j.ID)
				}
			} else if j.Kind == "derived_index" {
				if d.Derived != nil {
					_ = d.Derived.Process(ctx, j.ID)
				}
			} else if j.Kind == "scan" {
				if d.Scans != nil {
					_ = d.Scans.Process(ctx, j.ID)
				}
			} else {
				_ = d.Imports.Process(ctx, j.ID)
			}
		}
		// Schedule retention admission polling AFTER dispatching any already-queued
		// retention_sweep job so polling never starves ScheduleRetention on activeTurn.
		if retentionPhases != nil {
			if retentionScheduler != nil {
				if err := retentionScheduler.ScheduleRetentionPoll(ctx); err != nil {
					if ctx.Err() != nil {
						return nil
					}
					return err
				}
			} else if err := retentionPhases.PollRetention(ctx); err != nil {
				if ctx.Err() != nil {
					return nil
				}
				return err
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-tickCh:
		}
	}
}
