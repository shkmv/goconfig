package goconfig

// Load generic configuration into a struct.
// example:
//
//	cfg, err := Load[Config](WithEnv("APP_"))
func Load[T any](opts ...Option) (T, error) {
	var zero T

	cfg := New()
	defer cfg.Close()
	for _, opt := range opts {
		opt(cfg)
	}

	var target T
	if err := cfg.Bind(&target); err != nil {
		return zero, err
	}

	return target, nil
}
