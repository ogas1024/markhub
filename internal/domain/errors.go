package domain

import "errors"

var (
	ErrUnauthorized  = errors.New("unauthorized")
	ErrForbidden     = errors.New("forbidden")
	ErrNotFound      = errors.New("not found")
	ErrConflict      = errors.New("conflict")
	ErrInvalidInput  = errors.New("invalid input")
	ErrRateLimited   = errors.New("too many attempts, please retry later")
	ErrTOTPRequired  = errors.New("totp code required")
	ErrInvalidTOTP   = errors.New("invalid totp code")
	ErrAlreadyExists = errors.New("already exists")
	ErrPermanent     = errors.New("permanent failure")
)
