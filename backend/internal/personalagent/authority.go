package personalagent

import (
	"context"
	"errors"
)

type authorityKey struct{}
type authority struct {
	resources, consent func(context.Context) error
}

var ErrAuthority = errors.New("native action is no longer authorized")

func Reauthorize(ctx context.Context) error {
	a, _ := ctx.Value(authorityKey{}).(authority)
	return checkAuthority(ctx, a.resources)
}
func CheckConsent(ctx context.Context) error {
	a, _ := ctx.Value(authorityKey{}).(authority)
	return checkAuthority(ctx, a.consent)
}
func checkAuthority(ctx context.Context, check func(context.Context) error) error {
	if ctx.Err() != nil || check == nil {
		return errors.Join(ErrNoEffect, ErrAuthority)
	}
	if err := check(ctx); err != nil {
		return errors.Join(ErrNoEffect, ErrAuthority, err)
	}
	return nil
}
