package timeutil

import "time"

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
