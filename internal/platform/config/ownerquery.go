package config

import "fmt"

const (
	HealthOnly = "health-only"
	OwnerQuery = "owner-query"
)

func (c Config) validateAPIMode() error {
	if c.Role == Worker {
		if c.APIMode != HealthOnly || c.OwnerQueryFile != "" {
			return fmt.Errorf("invalid Worker capability")
		}
		return nil
	}
	if c.APIMode == HealthOnly && c.OwnerQueryFile == "" {
		return nil
	}
	if c.APIMode == OwnerQuery && normalizedLocalPath(c.OwnerQueryFile) {
		return nil
	}
	return fmt.Errorf("invalid API capability configuration")
}
