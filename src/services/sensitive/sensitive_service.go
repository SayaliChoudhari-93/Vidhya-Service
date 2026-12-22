// Package sensitive keeps a student's most sensitive data: Aadhaar number,
// social category / RTE admission and medical details
// (docs/architecture/sensitive-data.md, DATA-08).
//
// Every value is encrypted before it reaches the database (AES-256-GCM
// under PII_ENCRYPTION_KEY, bound to the student and the field) and
// decrypted only here. Who may see which field is decided by the web layer;
// this package never returns the full Aadhaar number except through
// RevealAadhaar, which the web layer allows only with a reason and audits.
package sensitive

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/util"
)

// Maximum lengths of the free-text medical fields, in characters.
const (
	MaxAllergies           = 500
	MaxEmergencyConditions = 1000
	MaxMedicalNotes        = 2000
	MaxAccommodations      = 1000
)

// Field contexts: each ciphertext is bound to "<field>:<student id>".
const (
	ctxAadhaar   = "aadhaar"
	ctxCategory  = "category"
	ctxAllergies = "allergies"
	ctxEmergency = "emergency"
	ctxNotes     = "medical-notes"
	// ctxAccommodations: disability accommodations (RPwD Act 2016 s.16),
	// e.g. extra time in exams, a scribe, a seat near the board.
	ctxAccommodations = "accommodations"
)

// Service encrypts, validates and stores sensitive student details.
type Service struct {
	repo    *repository.SensitiveRepository
	box     *util.SecretBox
	hashKey []byte
	now     func() time.Time
}

// NewService builds the service. key is PII_ENCRYPTION_KEY; separate keys
// for encryption and for the Aadhaar duplicate index are derived from it.
func NewService(repo *repository.SensitiveRepository, key string) (*Service, error) {
	if len(key) < 16 {
		return nil, errors.New("sensitive.NewService: PII encryption key is missing or too short")
	}
	box, err := util.NewSecretBox("vidhya-pii-encryption:" + key)
	if err != nil {
		return nil, fmt.Errorf("sensitive.NewService: %w", err)
	}
	hk := sha256.Sum256([]byte("vidhya-pii-aadhaar-index:" + key))
	return &Service{repo: repo, box: box, hashKey: hk[:], now: time.Now}, nil
}

// Profile is the decrypted sensitive profile, without the full Aadhaar
// number (see RevealAadhaar). Empty strings mean "not recorded".
type Profile struct {
	StudentID           string
	HasAadhaar          bool
	AadhaarLast4        string
	Category            string
	RTEQuota            bool
	Allergies           string
	EmergencyConditions string
	MedicalNotes        string
	Accommodations      string
	UpdatedBy           string
	UpdatedAt           *time.Time
}

// MaskedAadhaar is the display form XXXX-XXXX-1234, or "" when none.
func (p Profile) MaskedAadhaar() string {
	if !p.HasAadhaar {
		return ""
	}
	return "XXXX-XXXX-" + p.AadhaarLast4
}

// categoryValue is the encrypted JSON of the category column.
type categoryValue struct {
	Category string `json:"category"`
	RTEQuota bool   `json:"rteQuota"`
}

// Get returns the decrypted profile of a student (an empty profile when
// nothing has been recorded).
func (s *Service) Get(ctx context.Context, schoolID, studentID string) (Profile, error) {
	row, err := s.repo.Get(ctx, schoolID, studentID)
	if err != nil {
		return Profile{}, err
	}
	return s.decrypt(studentID, row)
}

func (s *Service) decrypt(studentID string, row *model.StudentSensitiveProfile) (Profile, error) {
	p := Profile{StudentID: studentID}
	if row == nil {
		return p, nil
	}
	if row.AadhaarEnc != nil && row.AadhaarLast4 != nil {
		p.HasAadhaar, p.AadhaarLast4 = true, *row.AadhaarLast4
	}
	if row.CategoryEnc != nil {
		raw, err := s.open(*row.CategoryEnc, ctxCategory, studentID)
		if err != nil {
			return Profile{}, err
		}
		var c categoryValue
		if err := json.Unmarshal([]byte(raw), &c); err != nil {
			return Profile{}, fmt.Errorf("sensitive: category: %w", err)
		}
		p.Category, p.RTEQuota = c.Category, c.RTEQuota
	}
	for _, f := range []struct {
		enc *string
		ctx string
		dst *string
	}{
		{row.AllergiesEnc, ctxAllergies, &p.Allergies},
		{row.EmergencyConditionsEnc, ctxEmergency, &p.EmergencyConditions},
		{row.MedicalNotesEnc, ctxNotes, &p.MedicalNotes},
		{row.AccommodationsEnc, ctxAccommodations, &p.Accommodations},
	} {
		if f.enc == nil {
			continue
		}
		v, err := s.open(*f.enc, f.ctx, studentID)
		if err != nil {
			return Profile{}, err
		}
		*f.dst = v
	}
	if row.UpdatedBy != nil {
		p.UpdatedBy = *row.UpdatedBy
	}
	if !row.UpdatedAt.IsZero() {
		t := row.UpdatedAt
		p.UpdatedAt = &t
	}
	return p, nil
}

// RevealAadhaar returns the full 12-digit Aadhaar number. The caller must
// have checked the role, required a reason and recorded the reveal.
func (s *Service) RevealAadhaar(ctx context.Context, schoolID, studentID string) (string, error) {
	row, err := s.repo.Get(ctx, schoolID, studentID)
	if err != nil {
		return "", err
	}
	if row == nil || row.AadhaarEnc == nil {
		return "", apperrors.WithMessage(apperrors.ErrNotFound, "no Aadhaar number is recorded for this student")
	}
	return s.open(*row.AadhaarEnc, ctxAadhaar, studentID)
}

// Update is a change to the profile. A nil field is left as it is; an
// empty string clears it.
type Update struct {
	Aadhaar             *string `json:"aadhaar,omitempty"`
	Category            *string `json:"category,omitempty"`
	RTEQuota            *bool   `json:"rteQuota,omitempty"`
	Allergies           *string `json:"allergies,omitempty"`
	EmergencyConditions *string `json:"emergencyConditions,omitempty"`
	MedicalNotes        *string `json:"medicalNotes,omitempty"`
	Accommodations      *string `json:"accommodations,omitempty"`
}

// OfficeFields reports whether the update touches Aadhaar or category,
// which only the school office (ADMIN, PRINCIPAL) may change.
func (u Update) OfficeFields() bool {
	return u.Aadhaar != nil || u.Category != nil || u.RTEQuota != nil
}

// Empty reports whether the update changes nothing.
func (u Update) Empty() bool {
	return !u.OfficeFields() && u.Allergies == nil && u.EmergencyConditions == nil && u.MedicalNotes == nil && u.Accommodations == nil
}

// Save validates, encrypts and stores the update, and returns the new
// profile.
func (s *Service) Save(ctx context.Context, schoolID, studentID, actorID string, u Update) (Profile, error) {
	if u.Empty() {
		return Profile{}, apperrors.WithMessage(apperrors.ErrInvalidPayload, "nothing to update")
	}
	var aadhaar string
	if u.Aadhaar != nil && strings.TrimSpace(*u.Aadhaar) != "" {
		n, err := NormalizeAadhaar(*u.Aadhaar)
		if err != nil {
			return Profile{}, err
		}
		aadhaar = n
	}
	texts := []struct {
		v    *string
		max  int
		name string
	}{
		{u.Allergies, MaxAllergies, "allergies"},
		{u.EmergencyConditions, MaxEmergencyConditions, "emergencyConditions"},
		{u.MedicalNotes, MaxMedicalNotes, "medicalNotes"},
		{u.Accommodations, MaxAccommodations, "accommodations"},
	}
	for _, t := range texts {
		if t.v == nil {
			continue
		}
		*t.v = strings.TrimSpace(*t.v)
		if err := checkText(*t.v, t.max, t.name); err != nil {
			return Profile{}, err
		}
	}
	if u.Category != nil {
		c := strings.ToUpper(strings.TrimSpace(*u.Category))
		u.Category = &c
		if c != "" && !validCategory(c) {
			return Profile{}, apperrors.WithMessage(apperrors.ErrInvalidPayload,
				"category must be one of "+strings.Join(model.SocialCategories, ", "))
		}
	}

	row, err := s.repo.Update(ctx, schoolID, studentID, func(tx *repository.SensitiveRepository, p *model.StudentSensitiveProfile) error {
		if u.Aadhaar != nil {
			if err := s.setAadhaar(ctx, tx, schoolID, studentID, aadhaar, p); err != nil {
				return err
			}
		}
		if u.Category != nil || u.RTEQuota != nil {
			if err := s.setCategory(studentID, u, p); err != nil {
				return err
			}
		}
		for _, f := range []struct {
			v   *string
			ctx string
			dst **string
		}{
			{u.Allergies, ctxAllergies, &p.AllergiesEnc},
			{u.EmergencyConditions, ctxEmergency, &p.EmergencyConditionsEnc},
			{u.MedicalNotes, ctxNotes, &p.MedicalNotesEnc},
			{u.Accommodations, ctxAccommodations, &p.AccommodationsEnc},
		} {
			if f.v == nil {
				continue
			}
			enc, err := s.sealOrNil(*f.v, f.ctx, studentID)
			if err != nil {
				return err
			}
			*f.dst = enc
		}
		actor := actorID
		p.UpdatedBy, p.UpdatedAt = &actor, s.now().UTC()
		return nil
	})
	if err != nil {
		var ae *apperrors.AppError
		if errors.As(err, &ae) {
			return Profile{}, ae
		}
		if t := apperrors.TranslateDBError(err); t != err {
			return Profile{}, t
		}
		return Profile{}, err
	}
	return s.decrypt(studentID, row)
}

func (s *Service) setAadhaar(ctx context.Context, tx *repository.SensitiveRepository, schoolID, studentID, number string, p *model.StudentSensitiveProfile) error {
	if number == "" {
		p.AadhaarEnc, p.AadhaarLast4, p.AadhaarHash = nil, nil, nil
		return nil
	}
	hash := s.aadhaarHash(number)
	holder, err := tx.AadhaarHolder(ctx, schoolID, hash)
	if err != nil {
		return err
	}
	if holder != "" && holder != studentID {
		// Do not say which student holds it.
		return apperrors.WithMessage(apperrors.ErrConflict, "this Aadhaar number is already recorded for another student of the school")
	}
	enc, err := s.box.SealFor(number, fieldContext(ctxAadhaar, studentID))
	if err != nil {
		return err
	}
	last4 := number[8:]
	p.AadhaarEnc, p.AadhaarLast4, p.AadhaarHash = &enc, &last4, &hash
	return nil
}

func (s *Service) setCategory(studentID string, u Update, p *model.StudentSensitiveProfile) error {
	cur := categoryValue{}
	if p.CategoryEnc != nil {
		raw, err := s.open(*p.CategoryEnc, ctxCategory, studentID)
		if err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(raw), &cur); err != nil {
			return fmt.Errorf("sensitive: category: %w", err)
		}
	}
	if u.Category != nil {
		cur.Category = *u.Category
	}
	if u.RTEQuota != nil {
		cur.RTEQuota = *u.RTEQuota
	}
	if cur.RTEQuota && cur.Category != model.CategoryEWS && cur.Category != model.CategoryDG {
		return apperrors.WithMessage(apperrors.ErrInvalidPayload,
			"an RTE quota admission needs category EWS or DG")
	}
	if cur.Category == "" && !cur.RTEQuota {
		p.CategoryEnc = nil
		return nil
	}
	raw, _ := json.Marshal(cur)
	enc, err := s.box.SealFor(string(raw), fieldContext(ctxCategory, studentID))
	if err != nil {
		return err
	}
	p.CategoryEnc = &enc
	return nil
}

func (s *Service) sealOrNil(v, field, studentID string) (*string, error) {
	if v == "" {
		return nil, nil
	}
	enc, err := s.box.SealFor(v, fieldContext(field, studentID))
	if err != nil {
		return nil, err
	}
	return &enc, nil
}

func (s *Service) open(enc, field, studentID string) (string, error) {
	v, err := s.box.OpenFor(enc, fieldContext(field, studentID))
	if err != nil {
		// Wrong key, or a value moved between students or fields.
		return "", fmt.Errorf("sensitive: cannot decrypt %s of student %s: %w", field, studentID, err)
	}
	return v, nil
}

// aadhaarHash is the keyed hash used only to detect duplicates.
func (s *Service) aadhaarHash(number string) string {
	m := hmac.New(sha256.New, s.hashKey)
	m.Write([]byte(number))
	return hex.EncodeToString(m.Sum(nil))
}

func fieldContext(field, studentID string) string { return field + ":" + studentID }

func validCategory(c string) bool {
	for _, v := range model.SocialCategories {
		if v == c {
			return true
		}
	}
	return false
}

func checkText(v string, max int, name string) error {
	if utf8.RuneCountInString(v) > max {
		return apperrors.WithMessage(apperrors.ErrInvalidPayload, fmt.Sprintf("%s must be at most %d characters", name, max))
	}
	for _, r := range v {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return apperrors.WithMessage(apperrors.ErrInvalidPayload, name+" contains control characters")
		}
	}
	return nil
}

// NormalizeAadhaar strips spaces and hyphens and checks that the result is
// a well-formed Aadhaar number: 12 digits, not starting with 0 or 1, with a
// valid Verhoeff check digit. The error never echoes the number.
func NormalizeAadhaar(in string) (string, error) {
	var b strings.Builder
	for _, r := range in {
		switch {
		case r == ' ' || r == '-':
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			return "", apperrors.WithMessage(apperrors.ErrInvalidPayload, "aadhaar must contain only digits")
		}
	}
	n := b.String()
	if len(n) != 12 {
		return "", apperrors.WithMessage(apperrors.ErrInvalidPayload, "aadhaar must have 12 digits")
	}
	if n[0] == '0' || n[0] == '1' {
		return "", apperrors.WithMessage(apperrors.ErrInvalidPayload, "aadhaar cannot start with 0 or 1")
	}
	if !VerhoeffValid(n) {
		return "", apperrors.WithMessage(apperrors.ErrInvalidPayload, "aadhaar check digit is wrong; please re-check the number")
	}
	return n, nil
}

// Verhoeff tables (the checksum UIDAI uses for Aadhaar).
var (
	verhoeffD = [10][10]int{
		{0, 1, 2, 3, 4, 5, 6, 7, 8, 9}, {1, 2, 3, 4, 0, 6, 7, 8, 9, 5},
		{2, 3, 4, 0, 1, 7, 8, 9, 5, 6}, {3, 4, 0, 1, 2, 8, 9, 5, 6, 7},
		{4, 0, 1, 2, 3, 9, 5, 6, 7, 8}, {5, 9, 8, 7, 6, 0, 4, 3, 2, 1},
		{6, 5, 9, 8, 7, 1, 0, 4, 3, 2}, {7, 6, 5, 9, 8, 2, 1, 0, 4, 3},
		{8, 7, 6, 5, 9, 3, 2, 1, 0, 4}, {9, 8, 7, 6, 5, 4, 3, 2, 1, 0},
	}
	verhoeffP = [8][10]int{
		{0, 1, 2, 3, 4, 5, 6, 7, 8, 9}, {1, 5, 7, 6, 2, 8, 3, 0, 9, 4},
		{5, 8, 0, 3, 7, 9, 6, 1, 4, 2}, {8, 9, 1, 6, 0, 4, 3, 5, 2, 7},
		{9, 4, 5, 3, 1, 2, 6, 8, 7, 0}, {4, 2, 8, 6, 5, 7, 3, 9, 0, 1},
		{2, 7, 9, 3, 8, 0, 6, 4, 1, 5}, {7, 0, 4, 6, 9, 1, 3, 2, 5, 8},
	}
	verhoeffInv = [10]int{0, 4, 3, 2, 1, 5, 6, 7, 8, 9}
)

// VerhoeffValid reports whether the digit string ends in a valid Verhoeff
// check digit.
func VerhoeffValid(digits string) bool {
	c := 0
	for i := 0; i < len(digits); i++ {
		d := digits[len(digits)-1-i]
		if d < '0' || d > '9' {
			return false
		}
		c = verhoeffD[c][verhoeffP[i%8][d-'0']]
	}
	return c == 0
}

// VerhoeffDigit returns the check digit to append to digits.
func VerhoeffDigit(digits string) byte {
	c := 0
	for i := 0; i < len(digits); i++ {
		d := digits[len(digits)-1-i]
		c = verhoeffD[c][verhoeffP[(i+1)%8][d-'0']]
	}
	return byte('0' + verhoeffInv[c])
}
