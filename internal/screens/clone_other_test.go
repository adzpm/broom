//go:build !darwin

package screens

func clone(string, string) error { return ErrNotMac }

func trimAllocation(string) error { return nil }
