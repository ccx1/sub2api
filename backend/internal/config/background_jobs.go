package config

// RunsBackgroundJobs keeps the existing single-process runtime behavior.
// The local branch has no gateway-only runtime role, so background services
// remain enabled for every configured instance.
func (c *Config) RunsBackgroundJobs() bool { return true }
