package i18n

// Stored is a Msg kept in the database (signals.basis JSON): the key and its
// args, a label arg as a nested message. Text renders it in the reader's
// language when it is read, so text saved under one language reads right
// after CHIRON_LANG changes.
type Stored struct {
	Key  string      `json:"key"`
	Args []StoredArg `json:"args,omitempty"`
}

// StoredArg is one arg of a Stored: a plain value, or a nested message.
type StoredArg struct {
	V string  `json:"v,omitempty"`
	M *Stored `json:"m,omitempty"`
}

// Stored is m in its database form.
func (m Msg) Stored() Stored {
	s := Stored{Key: m.Key}
	for _, p := range m.Params {
		if p.label != nil {
			inner := p.label.Stored()
			s.Args = append(s.Args, StoredArg{M: &inner})
			continue
		}
		s.Args = append(s.Args, StoredArg{V: p.Value})
	}
	return s
}

// Text is the stored message in Lang().
func (s Stored) Text() string {
	if s.Key == DayKey && len(s.Args) == 1 && s.Args[0].M == nil {
		return DayText(Lang(), s.Args[0].V)
	}
	args := make([]any, len(s.Args))
	for i, a := range s.Args {
		if a.M != nil {
			args[i] = a.M.Text()
		} else {
			args[i] = a.V
		}
	}
	return T(s.Key, args...)
}

// StoredList is msgs in their database form.
func StoredList(msgs []Msg) []Stored {
	out := make([]Stored, len(msgs))
	for i, m := range msgs {
		out[i] = m.Stored()
	}
	return out
}
