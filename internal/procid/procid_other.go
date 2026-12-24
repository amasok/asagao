//go:build !darwin && !linux

package procid

func readable() error { return ErrUnknown }

func look(int) (seen, error) { return seen{}, ErrUnknown }

func image(int) string { return "" }
