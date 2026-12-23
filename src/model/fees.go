package model

import (
	"database/sql/driver"
	"fmt"
	"strings"
	"time"
)

// Fee statuses of a StudentFee row.
const (
	FeeDue     = "DUE"
	FeePartial = "PARTIAL"
	FeePaid    = "PAID"
	FeeWaived  = "WAIVED"
)

// Payment modes. ONLINE is used by a payment gateway, never at the counter.
var PaymentModes = []string{"CASH", "UPI", "CARD", "CHEQUE", "NETBANKING", "DD", "ONLINE"}

// Fee plan frequencies.
var FeeFrequencies = []string{"ONE_TIME", "MONTHLY", "BI_MONTHLY", "QUARTERLY", "HALF_YEARLY", "ANNUAL"}

// StringList is a []string stored as one comma-separated column.
type StringList []string

// Value implements driver.Valuer.
func (l StringList) Value() (driver.Value, error) { return strings.Join(l, ","), nil }

// Scan implements sql.Scanner.
func (l *StringList) Scan(src interface{}) error {
	var s string
	switch v := src.(type) {
	case string:
		s = v
	case []byte:
		s = string(v)
	case nil:
		*l = nil
		return nil
	default:
		return fmt.Errorf("StringList: cannot scan %T", src)
	}
	*l = nil
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			*l = append(*l, p)
		}
	}
	return nil
}

// FeePolicy holds one school's fee rules for one academic year.
type FeePolicy struct {
	ID                    string     `json:"id" gorm:"column:id;primaryKey"`
	SchoolID              string     `json:"schoolId" gorm:"column:school_id"`
	AcademicYearID        string     `json:"academicYearId" gorm:"column:academic_year_id"`
	DueDay                int        `json:"dueDay" gorm:"column:due_day"`
	LateFeeType           string     `json:"lateFeeType" gorm:"column:late_fee_type"`
	LateFeeAmount         float64    `json:"lateFeeAmount" gorm:"column:late_fee_amount"`
	LateFeeGraceDays      int        `json:"lateFeeGraceDays" gorm:"column:late_fee_grace_days"`
	LateFeeMax            float64    `json:"lateFeeMax" gorm:"column:late_fee_max"`
	PartialPaymentAllowed bool       `json:"partialPaymentAllowed" gorm:"column:partial_payment_allowed"`
	PaymentModes          StringList `json:"paymentModes" gorm:"column:payment_modes;type:varchar(200)"`
	ReceiptPrefix         string     `json:"receiptPrefix" gorm:"column:receipt_prefix"`
	UpdatedBy             *string    `json:"updatedBy,omitempty" gorm:"column:updated_by"`
	CreatedAt             time.Time  `json:"createdAt" gorm:"column:created_at"`
	UpdatedAt             time.Time  `json:"updatedAt" gorm:"column:updated_at"`
}

func (FeePolicy) TableName() string { return "fee_policies" }

// FeePlan charges one fee item to some classes for a year at a frequency.
// Amount is per instalment (e.g. ₹3,000 per month for MONTHLY).
type FeePlan struct {
	ID             string    `json:"id" gorm:"column:id;primaryKey"`
	SchoolID       string    `json:"schoolId" gorm:"column:school_id"`
	AcademicYearID string    `json:"academicYearId" gorm:"column:academic_year_id"`
	FeeItemID      string    `json:"feeItemId" gorm:"column:fee_item_id"`
	Amount         float64   `json:"amount" gorm:"column:amount"`
	Frequency      string    `json:"frequency" gorm:"column:frequency"`
	CreatedBy      *string   `json:"createdBy,omitempty" gorm:"column:created_by"`
	ClassIDs       []string  `json:"classIds" gorm:"-"`
	CreatedAt      time.Time `json:"createdAt" gorm:"column:created_at"`
}

func (FeePlan) TableName() string { return "fee_plans" }

// FeePlanClass links a plan to a class.
type FeePlanClass struct {
	FeePlanID string `gorm:"column:fee_plan_id;primaryKey"`
	ClassID   string `gorm:"column:class_id;primaryKey"`
}

func (FeePlanClass) TableName() string { return "fee_plan_classes" }

// FeeConcessionType is a discount a school offers (sibling, staff ward, RTE).
// FeeItemID nil means it applies to every fee item.
type FeeConcessionType struct {
	ID        string    `json:"id" gorm:"column:id;primaryKey"`
	SchoolID  string    `json:"schoolId" gorm:"column:school_id"`
	Code      string    `json:"code" gorm:"column:code"`
	Name      string    `json:"name" gorm:"column:name"`
	Percent   float64   `json:"percent" gorm:"column:percent"`
	FeeItemID *string   `json:"feeItemId,omitempty" gorm:"column:fee_item_id"`
	CreatedAt time.Time `json:"createdAt" gorm:"column:created_at"`
}

func (FeeConcessionType) TableName() string { return "fee_concession_types" }

// StudentConcession gives a concession type to a student.
type StudentConcession struct {
	ID               string    `json:"id" gorm:"column:id;primaryKey"`
	SchoolID         string    `json:"schoolId" gorm:"column:school_id"`
	StudentUserID    string    `json:"studentUserId" gorm:"column:student_user_id"`
	ConcessionTypeID string    `json:"concessionTypeId" gorm:"column:concession_type_id"`
	Reason           string    `json:"reason,omitempty" gorm:"column:reason"`
	GrantedBy        *string   `json:"grantedBy,omitempty" gorm:"column:granted_by"`
	CreatedAt        time.Time `json:"createdAt" gorm:"column:created_at"`
	// ConcessionName is filled on lists (not stored).
	ConcessionName string `json:"concessionName,omitempty" gorm:"-"`
}

func (StudentConcession) TableName() string { return "student_concessions" }

// Payment statuses.
const (
	PaymentSuccess  = "SUCCESS"
	PaymentReversed = "REVERSED"
)

// FeePayment is one payment received, with its receipt number.
type FeePayment struct {
	ID             string              `json:"id" gorm:"column:id;primaryKey"`
	SchoolID       string              `json:"schoolId" gorm:"column:school_id"`
	StudentUserID  string              `json:"studentUserId" gorm:"column:student_user_id"`
	ReceiptNo      string              `json:"receiptNo" gorm:"column:receipt_no"`
	Amount         float64             `json:"amount" gorm:"column:amount"`
	Mode           string              `json:"mode" gorm:"column:mode"`
	Reference      string              `json:"reference,omitempty" gorm:"column:reference"`
	PaidOn         time.Time           `json:"paidOn" gorm:"column:paid_on"`
	Note           string              `json:"note,omitempty" gorm:"column:note"`
	CollectedBy    *string             `json:"collectedBy,omitempty" gorm:"column:collected_by"`
	Status         string              `json:"status" gorm:"column:status"`
	ReversedBy     *string             `json:"reversedBy,omitempty" gorm:"column:reversed_by"`
	ReversedAt     *time.Time          `json:"reversedAt,omitempty" gorm:"column:reversed_at"`
	ReversalReason string              `json:"reversalReason,omitempty" gorm:"column:reversal_reason"`
	Allocations    []PaymentAllocation `json:"allocations,omitempty" gorm:"-"`
	CreatedAt      time.Time           `json:"createdAt" gorm:"column:created_at"`
}

func (FeePayment) TableName() string { return "fee_payments" }

// PaymentAllocation is the part of a payment applied to one student fee.
type PaymentAllocation struct {
	ID           string  `json:"id" gorm:"column:id;primaryKey"`
	PaymentID    string  `json:"paymentId" gorm:"column:payment_id"`
	StudentFeeID string  `json:"studentFeeId" gorm:"column:student_fee_id"`
	Amount       float64 `json:"amount" gorm:"column:amount"`
}

func (PaymentAllocation) TableName() string { return "fee_payment_allocations" }

// ReceiptCounter numbers receipts per school and prefix.
type ReceiptCounter struct {
	SchoolID string `gorm:"column:school_id;primaryKey"`
	Prefix   string `gorm:"column:prefix;primaryKey"`
	LastNo   int64  `gorm:"column:last_no"`
}

func (ReceiptCounter) TableName() string { return "fee_receipt_counters" }
