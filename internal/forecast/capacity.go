package forecast

import "fmt"

// DailyCapacity is the focus time left on each of the first days from Start
// after weekends, holidays and planned interruptions — the c_d before
// random unplanned loss. The availability screen (S5-1) shows it as is.
func (c Calendar) DailyCapacity(days int) ([]float64, error) {
	if err := c.validate(); err != nil {
		return nil, err
	}
	if days <= 0 || days > MaxHorizonDays {
		return nil, fmt.Errorf("%w: days must be in 1..%d", ErrInvalidInput, MaxHorizonDays)
	}
	return c.baseCapacity()[:days], nil
}
