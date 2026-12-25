package timeutil

import "time"

func FormatOrUnknown(value time.Time, layout string) string {
	if value.IsZero() {
		return "unknown"
	}
	return value.Format(layout)
}

func Parse(value string) (time.Time, error) {
	if value == "" {
		return time.Time{}, nil
	}
	return time.Parse(time.RFC3339, value)
}

func ParsePtr(value *string) (*time.Time, error) {
	if value == nil || *value == "" {
		return nil, nil
	}
	t, err := Parse(*value)
	if err != nil {
		return nil, err
	}
	return &t, nil
}
