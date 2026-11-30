// Package secret contains the secret manager interface which is used to manage secret values.
package secret

import "context"

//go:generate go tool mockery --name Manager --inpackage --case underscore

// Manager manages secret values
type Manager interface {
	Create(ctx context.Context, key string, value string, opts ...Option) ([]byte, error)
	Update(ctx context.Context, key string, secretData []byte, newValue string, opts ...Option) ([]byte, error)
	Get(ctx context.Context, key string, secretData []byte, opts ...Option) (string, error)
}

// Option customizes one secret manager call. It's a plain value rather than a function so that calls with
// options can be compared, as mocks do.
type Option struct {
	purpose string
}

// WithPurpose marks a secret that isn't a namespace variable with what it's for, such as the audit PII
// intermediate data key. A plugin must bind the purpose to the secret, in place of the key, so that a secret made
// for one purpose can't be read for another purpose or as a variable, even under the same key. Secrets without
// a purpose are namespace variables, bound to their key.
func WithPurpose(purpose string) Option {
	return Option{purpose: purpose}
}

// Options holds the options of one call, for plugins to read.
type Options struct {
	// Purpose is what the secret is for, empty for namespace variables.
	Purpose string
}

// ApplyOptions collects a call's options. When an option is given more than once, the last one wins.
func ApplyOptions(opts []Option) Options {
	var o Options
	for _, opt := range opts {
		if opt.purpose != "" {
			o.Purpose = opt.purpose
		}
	}
	return o
}

// NoopManager is a secret manager that does nothing
type NoopManager struct{}

// Create does nothing and returns the value unchanged. It stores nothing, so there's nothing to bind a purpose
// to.
func (m *NoopManager) Create(_ context.Context, _ string, value string, _ ...Option) ([]byte, error) {
	return []byte(value), nil
}

// Update does nothing and returns the new value unchanged
func (m *NoopManager) Update(_ context.Context, _ string, _ []byte, newValue string, _ ...Option) ([]byte, error) {
	return []byte(newValue), nil
}

// Get does nothing and returns the secret data unchanged
func (m *NoopManager) Get(_ context.Context, _ string, secretData []byte, _ ...Option) (string, error) {
	return string(secretData), nil
}
