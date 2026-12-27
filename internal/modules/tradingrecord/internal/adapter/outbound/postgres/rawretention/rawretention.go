// Package rawretention is whether an original file can still be read again, which the ImportSession queries and the
// evidence of an Analysis result both show.
package rawretention

// ReparseableAfter is the SQL of it for the trading_source_artifacts row aliased d. The current time has to follow.
const ReparseableAfter = `d.retention_status='ACTIVE' AND d.object_key IS NOT NULL AND d.wrapped_dek IS NOT NULL
            AND d.key_version IS NOT NULL AND d.raw_expires_at>`
