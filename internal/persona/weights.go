package persona

import (
	"github.com/forgen-team/chiron/internal/i18n"
)

// [제안값] bounds for the 축 가중치 screen (등급 무게, I(a)).
// The defaults are 1.0 (importance) and the grade table; the bounds
// keep a weight from silencing or dominating everything else.
const (
	MinImportance  = 0.0
	MaxImportance  = 3.0
	MinGradeWeight = 0.0
	MaxGradeWeight = 2.0
)

// AxisWeight is one axis_weights row: an importance override for the
// selection and grade-weight overrides for the confidence. Nil / empty
// means "use the default".
type AxisWeight struct {
	Importance   *float64
	GradeWeights map[Grade]float64
}

// Validate checks the bounds and grade names.
func (w AxisWeight) Validate() error {
	if w.Importance != nil && (*w.Importance < MinImportance || *w.Importance > MaxImportance) {
		return i18n.E("settings.bad_importance", i18n.P("min", MinImportance), i18n.P("max", MaxImportance))
	}
	for g, v := range w.GradeWeights {
		if !knownGrade(g) {
			return i18n.E("settings.unknown_grade", i18n.P("grade", g))
		}
		if v < MinGradeWeight || v > MaxGradeWeight {
			return i18n.E("settings.bad_grade_weight", i18n.P("min", MinGradeWeight), i18n.P("max", MaxGradeWeight))
		}
	}
	return nil
}

// Params returns base with the grade overrides applied.
func (w AxisWeight) Params(base Params) Params { return base.WithGradeWeights(w.GradeWeights) }

// ImportanceOr returns the override or the axis default (I(a)).
func (w AxisWeight) ImportanceOr(def float64) float64 {
	if w.Importance != nil {
		return *w.Importance
	}
	return def
}

func knownGrade(g Grade) bool {
	for _, known := range Grades {
		if g == known {
			return true
		}
	}
	return false
}
