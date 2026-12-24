//go:build !darwin && !linux

package procid

func readable() error { return ErrUnknown }

func look(int) (uint64, error) { return 0, ErrUnknown }
