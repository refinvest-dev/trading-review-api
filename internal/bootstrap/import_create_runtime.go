package bootstrap

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing"
	"github.com/refinvest-dev/trading-review-api/internal/platform/config"
)

type importCreateRuntime struct {
	builds             command.PinBuildBindings
	replayProbeTimeout time.Duration
}

func decodeImportCreateRuntime(raw []byte, requestTimeout time.Duration) (importCreateRuntime, error) {
	var result importCreateRuntime
	fields, err := requiredObject(raw, "producerArtifactSha256", "readerArtifactSha256", "computeArtifactSha256", "replayProbeTimeout")
	if err != nil {
		return result, err
	}
	if result.builds, err = decodeBuildBindings(fields); err != nil {
		return importCreateRuntime{}, err
	}

	var budget string
	if json.Unmarshal(fields["replayProbeTimeout"], &budget) != nil {
		return importCreateRuntime{}, errOwnerRuntime
	}
	result.replayProbeTimeout, err = time.ParseDuration(budget)
	if err != nil || result.replayProbeTimeout <= 0 || result.replayProbeTimeout > requestTimeout {
		return importCreateRuntime{}, errOwnerRuntime
	}
	return result, nil
}

// decodeBuildBindings reads the independently measured build identities every pin-supply consumer needs.
func decodeBuildBindings(fields map[string]json.RawMessage) (command.PinBuildBindings, error) {
	var builds command.PinBuildBindings
	for _, field := range []struct {
		name  string
		value *string
	}{
		{"producerArtifactSha256", &builds.ProducerSHA256},
		{"readerArtifactSha256", &builds.ReaderSHA256},
		{"computeArtifactSha256", &builds.ComputeSHA256},
	} {
		if json.Unmarshal(fields[field.name], field.value) != nil || !isBuildSHA256(*field.value) {
			return command.PinBuildBindings{}, errOwnerRuntime
		}
	}
	return builds, nil
}

func isBuildSHA256(value string) bool {
	if len(value) != sha256.Size*2 || value != strings.ToLower(value) {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func prepareImportCreateRuntime(
	startup context.Context, selection ownerRuntime, pins config.ImportPins, nextID func(context.Context) (int64, error),
) (*importing.AdmissionOptions, error) {
	resolve, err := prepareImportPinResolver(startup, pins, selection.importCreate.builds)
	if err != nil {
		return nil, err
	}

	return &importing.AdmissionOptions{
		NextID:             nextID,
		Now:                selection.admission.Now,
		ResolvePins:        resolve,
		ReplayProbeTimeout: selection.importCreate.replayProbeTimeout,
	}, nil
}
