//go:build !darwin && !linux

package auth

import "errors"

func peerPID(int) (int, error) { return 0, errors.ErrUnsupported }

func parentPID(int) (int, error) { return 0, errors.ErrUnsupported }
