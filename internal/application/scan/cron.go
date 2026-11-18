package scan

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/big"
	"time"
	_ "time/tzdata"

	"haeryong.local/haeryong/internal/domain"
)

const MaxCronHorizonDays = 3000

var ErrNoMatchWithinHorizon = errors.New("no_match_within_horizon")

type CronSpec struct {
	Raw                   string
	Minutes               [60]bool
	Hours                 [24]bool
	DaysOfMonth           [32]bool
	Months                [13]bool
	DaysOfWeek            [7]bool
	DomWild               bool
	DowWild               bool
	MatchingMinutesPerDay int
}

func ParseCronExpression(expr string) (CronSpec, error) {
	parsed, err := domain.ParseCronFields(expr)
	if err != nil {
		return CronSpec{}, err
	}
	return CronSpec{
		Raw:                   parsed.Raw,
		Minutes:               parsed.Minutes,
		Hours:                 parsed.Hours,
		DaysOfMonth:           parsed.DaysOfMonth,
		Months:                parsed.Months,
		DaysOfWeek:            parsed.DaysOfWeek,
		DomWild:               parsed.DomWild,
		DowWild:               parsed.DowWild,
		MatchingMinutesPerDay: parsed.MatchingMinutesPerDay,
	}, nil
}

func daysInMonth(year int, month time.Month) int {
	return time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

func (s CronSpec) matchesDate(year int, month time.Month, day int) bool {
	m := int(month)
	if m < 1 || m > 12 || !s.Months[m] {
		return false
	}
	if day < 1 || day > daysInMonth(year, month) {
		return false
	}
	wd := int(time.Date(year, month, day, 0, 0, 0, 0, time.UTC).Weekday())
	domMatch := s.DaysOfMonth[day]
	dowMatch := s.DaysOfWeek[wd]
	if !s.DomWild && !s.DowWild {
		return domMatch || dowMatch
	}
	return domMatch && dowMatch
}

// resolveLocalMinuteEarliestUTC resolves a local calendar wall minute
// (year, month, day, hour, minute, 00) in loc to its earliest actual UTC
// instant. Using ZoneBounds() across [wallSec-36h, wallSec+36h], it handles
// arbitrary timezone offset deltas (including 1-hour and 30-minute DST zones):
//   - If the local wall minute does not exist (spring-forward gap), returns false.
//   - If the local wall minute repeats (fall-back transition), returns the
//     earliest actual UTC instant once.
func resolveLocalMinuteEarliestUTC(year int, month time.Month, day, hour, minute int, loc *time.Location) (time.Time, bool) {
	if loc == nil {
		loc = time.UTC
	}
	wallSec := time.Date(year, month, day, hour, minute, 0, 0, time.UTC).Unix()
	startSec := wallSec - 36*3600
	endSec := wallSec + 36*3600

	offsets := make([]int, 0, 4)
	addOffset := func(off int) {
		for _, existing := range offsets {
			if existing == off {
				return
			}
		}
		offsets = append(offsets, off)
	}

	probe := time.Unix(startSec, 0).In(loc)
	limit := time.Unix(endSec, 0)
	for i := 0; i < 16; i++ {
		_, off := probe.Zone()
		addOffset(off)
		_, boundEnd := probe.ZoneBounds()
		if boundEnd.IsZero() || !boundEnd.After(probe) || boundEnd.After(limit) {
			break
		}
		probe = boundEnd.In(loc)
	}
	_, endOff := limit.In(loc).Zone()
	addOffset(endOff)

	var best time.Time
	found := false
	for _, off := range offsets {
		candUTC := time.Unix(wallSec-int64(off), 0).UTC()
		local := candUTC.In(loc)
		if local.Year() == year && local.Month() == month && local.Day() == day &&
			local.Hour() == hour && local.Minute() == minute && local.Second() == 0 {
			if !found || candUTC.Before(best) {
				best = candUTC
				found = true
			}
		}
	}
	return best, found
}

// NextCronDueAfter computes the earliest UTC instant strictly after afterUTC
// matching spec in loc within MaxCronHorizonDays (3,000 local calendar days).
func NextCronDueAfter(ctx context.Context, spec CronSpec, loc *time.Location, afterUTC time.Time) (time.Time, bool, error) {
	if loc == nil {
		loc = time.UTC
	}
	afterUTC = afterUTC.UTC()
	anchorLocal := afterUTC.In(loc)
	startDate := time.Date(anchorLocal.Year(), anchorLocal.Month(), anchorLocal.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -1)

	for dayOffset := 0; dayOffset <= MaxCronHorizonDays+1; dayOffset++ {
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return time.Time{}, false, err
			}
		}
		curDate := startDate.AddDate(0, 0, dayOffset)
		y, m, d := curDate.Year(), curDate.Month(), curDate.Day()
		if !spec.matchesDate(y, m, d) {
			continue
		}
		var earliestOnDay time.Time
		foundOnDay := false
		for hr := 0; hr < 24; hr++ {
			if !spec.Hours[hr] {
				continue
			}
			for min := 0; min < 60; min++ {
				if !spec.Minutes[min] {
					continue
				}
				candUTC, ok := resolveLocalMinuteEarliestUTC(y, m, d, hr, min, loc)
				if !ok || !candUTC.After(afterUTC) {
					continue
				}
				if !foundOnDay || candUTC.Before(earliestOnDay) {
					earliestOnDay = candUTC
					foundOnDay = true
				}
			}
		}
		if foundOnDay {
			return earliestOnDay, true, nil
		}
	}
	return time.Time{}, false, nil
}

var (
	billionBig        = big.NewInt(1_000_000_000)
	minRFC3339UnixBig = big.NewInt(-62167219200) // 0000-01-01T00:00:00Z
	maxRFC3339UnixBig = big.NewInt(253402300799) // 9999-12-31T23:59:59Z
)

func timeToBigNano(t time.Time) *big.Int {
	u := t.UTC()
	sec := big.NewInt(u.Unix())
	sec.Mul(sec, billionBig)
	return sec.Add(sec, big.NewInt(int64(u.Nanosecond())))
}

func bigNanoToTime(nano *big.Int) (time.Time, error) {
	sec := new(big.Int)
	nsec := new(big.Int)
	sec.DivMod(nano, billionBig, nsec)
	if !sec.IsInt64() || sec.Cmp(minRFC3339UnixBig) < 0 || sec.Cmp(maxRFC3339UnixBig) > 0 {
		return time.Time{}, ErrNoMatchWithinHorizon
	}
	return time.Unix(sec.Int64(), nsec.Int64()).UTC(), nil
}

// NextIntervalDueAfter computes the earliest interval boundary strictly after
// afterUTC based on basisUTC and intervalSeconds (>= 60), using overflow-safe
// arbitrary-precision nanosecond arithmetic so large int64 intervalSeconds
// values never wrap time.Duration negative.
func NextIntervalDueAfter(basisUTC, afterUTC time.Time, intervalSeconds int64) (time.Time, error) {
	if intervalSeconds < 60 {
		return time.Time{}, fmt.Errorf("interval_seconds must be >= 60, got %d", intervalSeconds)
	}
	basisNano := timeToBigNano(basisUTC)
	afterNano := timeToBigNano(afterUTC)
	durNano := new(big.Int).Mul(big.NewInt(intervalSeconds), billionBig)

	if afterNano.Cmp(basisNano) < 0 {
		dueNano := new(big.Int).Add(basisNano, durNano)
		return bigNanoToTime(dueNano)
	}
	elapsed := new(big.Int).Sub(afterNano, basisNano)
	steps := new(big.Int).Quo(elapsed, durNano)
	steps.Add(steps, big.NewInt(1))
	dueNano := new(big.Int).Mul(steps, durNano)
	dueNano.Add(basisNano, dueNano)
	return bigNanoToTime(dueNano)
}

func clampBigIntToInt(v *big.Int) int {
	maxInt := big.NewInt(math.MaxInt)
	if v.Cmp(maxInt) >= 0 {
		return math.MaxInt
	}
	return int(v.Int64())
}

// CountDueSteps computes how many due boundaries in [firstDueUTC, nowUTC] have
// been reached (elapsedSteps >= 1 when !nowUTC.Before(firstDueUTC)) and the
// next strictly-future due timestamp nextDueUTC > nowUTC, without any silent
// truncation cap or time.Duration overflow.
func CountDueSteps(ctx context.Context, mode string, intervalSeconds int64, cronExpr, tzName string, basisUTC, firstDueUTC, nowUTC time.Time) (elapsedSteps int, nextDueUTC time.Time, foundNext bool, err error) {
	firstDueUTC = firstDueUTC.UTC()
	nowUTC = nowUTC.UTC()
	if nowUTC.Before(firstDueUTC) {
		return 0, firstDueUTC, true, nil
	}
	switch mode {
	case "interval":
		if intervalSeconds < 60 {
			return 0, time.Time{}, false, fmt.Errorf("interval_seconds must be >= 60, got %d", intervalSeconds)
		}
		firstNano := timeToBigNano(firstDueUTC)
		nowNano := timeToBigNano(nowUTC)
		durNano := new(big.Int).Mul(big.NewInt(intervalSeconds), billionBig)

		diff := new(big.Int).Sub(nowNano, firstNano)
		stepsAfterFirst := new(big.Int).Quo(diff, durNano)
		totalSteps := new(big.Int).Add(stepsAfterFirst, big.NewInt(1))
		elapsedSteps = clampBigIntToInt(totalSteps)

		nextDueNano := new(big.Int).Mul(totalSteps, durNano)
		nextDueNano.Add(firstNano, nextDueNano)
		nextDueUTC, err = bigNanoToTime(nextDueNano)
		if errors.Is(err, ErrNoMatchWithinHorizon) {
			return elapsedSteps, time.Time{}, false, nil
		}
		if err != nil {
			return elapsedSteps, time.Time{}, false, err
		}
		return elapsedSteps, nextDueUTC, true, nil

	case "calendar":
		if tzName == "" {
			tzName = "UTC"
		}
		loc, err := time.LoadLocation(tzName)
		if err != nil {
			return 0, time.Time{}, false, err
		}
		spec, err := ParseCronExpression(cronExpr)
		if err != nil {
			return 0, time.Time{}, false, err
		}
		count, err := countCronOccurrencesInWindow(ctx, spec, loc, firstDueUTC, nowUTC)
		if err != nil {
			return 0, time.Time{}, false, err
		}
		if count < 1 {
			count = 1
		}
		nextCand, nextFound, nextErr := NextCronDueAfter(ctx, spec, loc, nowUTC)
		if nextErr != nil {
			return count, time.Time{}, false, nextErr
		}
		return count, nextCand, nextFound, nil

	default:
		return 0, time.Time{}, false, nil
	}
}

// countCronOccurrencesInWindow computes the exact number of cron occurrences in
// [firstDueUTC, nowUTC] in a single day-by-day pass. For interior non-DST-transition
// days, all matching (hour, minute) pairs on that day are counted in O(1) via
// spec.MatchingMinutesPerDay; boundary and DST-transition days evaluate each
// matching (hour, minute) through resolveLocalMinuteEarliestUTC.
func countCronOccurrencesInWindow(ctx context.Context, spec CronSpec, loc *time.Location, firstDueUTC, nowUTC time.Time) (int, error) {
	if loc == nil {
		loc = time.UTC
	}
	firstLocal := firstDueUTC.In(loc)
	nowLocal := nowUTC.In(loc)
	startDate := time.Date(firstLocal.Year(), firstLocal.Month(), firstLocal.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -1)
	endDate := time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, 1)

	safeInteriorStart := firstDueUTC.Add(36 * time.Hour)
	safeInteriorEnd := nowUTC.Add(-36 * time.Hour)

	count := 0
	for curDate := startDate; !curDate.After(endDate); curDate = curDate.AddDate(0, 0, 1) {
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return count, err
			}
		}
		y, m, d := curDate.Year(), curDate.Month(), curDate.Day()
		if !spec.matchesDate(y, m, d) {
			continue
		}
		// Fast O(1) interior-day check when the entire local day is well inside
		// [firstDueUTC+36h, nowUTC-36h] and no timezone offset transition occurs
		// within the 24-hour window around curDate.
		if curDate.After(safeInteriorStart) && curDate.Before(safeInteriorEnd) {
			probeStart := time.Date(y, m, d, 0, 0, 0, 0, loc).Add(-12 * time.Hour)
			probeEnd := probeStart.Add(48 * time.Hour)
			_, boundEnd := probeStart.ZoneBounds()
			if boundEnd.IsZero() || boundEnd.After(probeEnd) {
				count += spec.MatchingMinutesPerDay
				continue
			}
		}
		for hr := 0; hr < 24; hr++ {
			if !spec.Hours[hr] {
				continue
			}
			for min := 0; min < 60; min++ {
				if !spec.Minutes[min] {
					continue
				}
				candUTC, ok := resolveLocalMinuteEarliestUTC(y, m, d, hr, min, loc)
				if !ok {
					continue
				}
				if !candUTC.Before(firstDueUTC) && !candUTC.After(nowUTC) {
					count++
				}
			}
		}
	}
	return count, nil
}
