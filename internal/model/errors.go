package model

import "errors"

var (
	ErrInvalidNumber    = errors.New("invalid number")
	ErrInvalidPath      = errors.New("invalid path")
	ErrNilObject        = errors.New("nil ordered object")
	ErrPathNotFound     = errors.New("path not found")
	ErrPathConflict     = errors.New("path already exists")
	ErrPathTypeConflict = errors.New("path component is not an object")
)
