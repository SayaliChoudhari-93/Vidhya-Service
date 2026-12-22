package audit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"vidhya-service/src/logger"
	"vidhya-service/src/model"
	"vidhya-service/src/requestid"
)

// Tamper evidence for the audit log (DATA-12). Every UTC day of a scope's
// audit rows (a school, or "" for platform rows) is hashed, and each day's
// seal is chained to the previous day's:
//
//	day_hash   = SHA-256 of the day's rows, in (created_at, id) order
//	chain_hash = SHA-256(previous chain_hash | day | row count | day_hash)
//
// A row that is changed, added or deleted after its day was sealed makes
// Verify fail for that day. Each new chain head is also written to the
// application log, which CloudWatch keeps for 180 days outside the
// database, so rewriting the seals table as well is caught by comparing
// with the log. Days are sealed once they ended more than SealDelay ago.

// SealDelay is how long after a UTC day ends before it is sealed, so slow
// writes of that day are in.
const SealDelay = time.Hour

func dayOf(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// rowHash writes the canonical form of a row: every column, separated by
// the unit separator, the row ended by the record separator.
func rowCanonical(b *strings.Builder, row *model.AuditLog) {
	str := func(p *string) string {
		if p == nil {
			return "\x00"
		}
		return *p
	}
	for _, f := range []string{
		row.ID, str(row.SchoolID), str(row.ActorID), row.Action, row.EntityType, row.EntityID,
		row.BeforeJSON, row.AfterJSON, row.RequestID, row.ActorRole, row.HTTPMethod, row.Route,
		strconv.Itoa(row.StatusCode), row.Outcome, row.Details, row.CreatedAt.UTC().Format(time.RFC3339Nano),
	} {
		b.WriteString(f)
		b.WriteByte(0x1f)
	}
	b.WriteByte(0x1e)
}

func chainHash(prev string, day time.Time, count int, dayHash string) string {
	sum := sha256.Sum256([]byte(prev + "|" + day.Format("2006-01-02") + "|" + strconv.Itoa(count) + "|" + dayHash))
	return hex.EncodeToString(sum[:])
}

// hashDay returns the hash and number of a scope's rows on a day.
func (r *Recorder) hashDay(ctx context.Context, scope string, day time.Time) (string, int, error) {
	q := r.db.WithContext(ctx).Model(&model.AuditLog{}).
		Where("created_at >= ? AND created_at < ?", day, day.AddDate(0, 0, 1))
	if scope == "" {
		q = q.Where("school_id IS NULL")
	} else {
		q = q.Where("school_id = ?", scope)
	}
	h := sha256.New()
	n := 0
	var batch []model.AuditLog
	err := q.Order("created_at, id").FindInBatches(&batch, 500, func(_ *gorm.DB, _ int) error {
		var b strings.Builder
		for i := range batch {
			rowCanonical(&b, &batch[i])
		}
		n += len(batch)
		_, err := h.Write([]byte(b.String()))
		return err
	}).Error
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// scopes returns every scope with audit rows before until.
func (r *Recorder) scopes(ctx context.Context, until time.Time) ([]string, error) {
	// COALESCE: platform rows (no school) form the "" scope.
	var ids []string
	err := r.db.WithContext(ctx).Model(&model.AuditLog{}).Where("created_at < ?", until).
		Distinct("COALESCE(school_id, '') AS scope").Order("scope").Pluck("scope", &ids).Error
	return ids, err
}

// SealResult reports what Seal did.
type SealResult struct {
	Scopes     int `json:"scopes"`
	DaysSealed int `json:"daysSealed"`
}

// Seal seals every finished day not sealed yet, for every scope, from the
// day after the scope's last seal (or its first row) up to the last day
// that ended SealDelay before now. Empty days are sealed too, so deleting
// all of a day's rows is caught.
func (r *Recorder) Seal(ctx context.Context, now time.Time) (SealResult, error) {
	res := SealResult{}
	last := dayOf(now.Add(-SealDelay)).AddDate(0, 0, -1) // last day that has ended
	scopes, err := r.scopes(ctx, last.AddDate(0, 0, 1))
	if err != nil {
		return res, fmt.Errorf("audit.Seal: %w", err)
	}
	for _, scope := range scopes {
		n, err := r.sealScope(ctx, scope, last, now)
		if err != nil {
			return res, fmt.Errorf("audit.Seal %q: %w", scope, err)
		}
		res.Scopes++
		res.DaysSealed += n
	}
	return res, nil
}

func (r *Recorder) sealScope(ctx context.Context, scope string, last, now time.Time) (int, error) {
	var prev model.AuditSeal
	err := r.db.WithContext(ctx).Where("scope = ?", scope).Order("day DESC").Take(&prev).Error
	var from time.Time
	prevChain := ""
	switch {
	case err == nil:
		from, prevChain = dayOf(prev.Day).AddDate(0, 0, 1), prev.ChainHash
	case errors.Is(err, gorm.ErrRecordNotFound):
		var first model.AuditLog
		q := r.db.WithContext(ctx).Model(&model.AuditLog{})
		if scope == "" {
			q = q.Where("school_id IS NULL")
		} else {
			q = q.Where("school_id = ?", scope)
		}
		if err := q.Order("created_at").Take(&first).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return 0, nil
			}
			return 0, err
		}
		from = dayOf(first.CreatedAt)
	default:
		return 0, err
	}
	n := 0
	for day := from; !day.After(last); day = day.AddDate(0, 0, 1) {
		dh, count, err := r.hashDay(ctx, scope, day)
		if err != nil {
			return n, err
		}
		seal := model.AuditSeal{Scope: scope, Day: day, RowCount: count, DayHash: dh,
			ChainHash: chainHash(prevChain, day, count, dh), SealedAt: now.UTC()}
		if err := r.db.WithContext(ctx).Create(&seal).Error; err != nil {
			return n, err
		}
		prevChain = seal.ChainHash
		n++
	}
	if n > 0 {
		logger.Log.InfoCtx(ctx, "AUDIT_SEAL scope=%q through=%s chain=%s", scope, last.Format("2006-01-02"), prevChain)
	}
	return n, nil
}

// Problem is a sealed day that no longer matches its seal.
type Problem struct {
	Day    string `json:"day"`
	Reason string `json:"reason"`
}

// VerifyResult is the outcome of checking a scope's seals.
type VerifyResult struct {
	OK          bool      `json:"ok"`
	DaysChecked int       `json:"daysChecked"`
	DaysPurged  int       `json:"daysPurged"`
	RowsChecked int       `json:"rowsChecked"`
	SealedUntil string    `json:"sealedUntil,omitempty"`
	ChainHead   string    `json:"chainHead,omitempty"`
	Problems    []Problem `json:"problems"`
}

// Verify recomputes every sealed day of a scope and the chain between
// them. Days removed by the retention purge are checked for their place in
// the chain only.
func (r *Recorder) Verify(ctx context.Context, scope string) (*VerifyResult, error) {
	var seals []model.AuditSeal
	if err := r.db.WithContext(ctx).Where("scope = ?", scope).Order("day").Find(&seals).Error; err != nil {
		return nil, fmt.Errorf("audit.Verify: %w", err)
	}
	res := &VerifyResult{OK: true, Problems: []Problem{}}
	prev := ""
	var expect time.Time
	for i, s := range seals {
		day := dayOf(s.Day)
		label := day.Format("2006-01-02")
		if i > 0 && !day.Equal(expect) {
			res.Problems = append(res.Problems, Problem{Day: label, Reason: "a seal is missing before this day"})
		}
		expect = day.AddDate(0, 0, 1)
		if chainHash(prev, day, s.RowCount, s.DayHash) != s.ChainHash {
			res.Problems = append(res.Problems, Problem{Day: label, Reason: "the seal does not follow from the previous day's"})
		}
		prev = s.ChainHash
		if s.Purged {
			res.DaysPurged++
			continue
		}
		dh, n, err := r.hashDay(ctx, scope, day)
		if err != nil {
			return nil, fmt.Errorf("audit.Verify: %w", err)
		}
		res.DaysChecked++
		res.RowsChecked += n
		switch {
		case n != s.RowCount:
			res.Problems = append(res.Problems, Problem{Day: label,
				Reason: fmt.Sprintf("%d rows sealed, %d found: rows were added or deleted", s.RowCount, n)})
		case dh != s.DayHash:
			res.Problems = append(res.Problems, Problem{Day: label, Reason: "rows were changed after the day was sealed"})
		}
	}
	if len(seals) > 0 {
		res.SealedUntil = dayOf(seals[len(seals)-1].Day).Format("2006-01-02")
		res.ChainHead = prev
	}
	res.OK = len(res.Problems) == 0
	return res, nil
}

// RunDaily seals finished days now and then every hour until ctx ends.
func (r *Recorder) RunDaily(ctx context.Context) {
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	for {
		run := requestid.ForJob(ctx, "audit-seal")
		if res, err := r.Seal(run, time.Now()); err != nil {
			logger.Log.ErrorCtx(run, "AUDIT_SEAL_FAILED", "%s", err)
		} else if res.DaysSealed > 0 {
			logger.Log.InfoCtx(run, "Audit log sealed: %d day(s) across %d scope(s)", res.DaysSealed, res.Scopes)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
