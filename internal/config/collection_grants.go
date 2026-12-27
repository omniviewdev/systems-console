package config

import (
	"errors"
	"fmt"
	"io"
	"os"

	pb "github.com/omniviewdev/systems-broker/api/policy/v1alpha1"
	"github.com/omniviewdev/systems-broker/pkg/policy"
	"github.com/omniviewdev/systems-broker/pkg/policy/yamlload"
)

// LoadCollectionGrants reads a collection grants file in the broker's YAML or JSON format and validates it.
// Problems name the file, line and column. The console never writes or widens a grant.
func LoadCollectionGrants(path string) (*pb.CollectionGrants, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("collection grants: %w", err)
	}
	data, err := io.ReadAll(io.LimitReader(file, yamlload.MaxInputBytes+1))
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return nil, fmt.Errorf("collection grants: %w", err)
	}
	if len(data) > yamlload.MaxInputBytes {
		return nil, errors.New("collection grants: the file is larger than 1 MiB")
	}
	grants := &pb.CollectionGrants{}
	if _, err = yamlload.Unmarshal(path, data, grants); err != nil {
		return nil, fmt.Errorf("collection grants: %w", err)
	}
	if err = policy.ValidateGrants(grants); err != nil {
		return nil, fmt.Errorf("collection grants %s: %w", yamlload.Printable(path), err)
	}
	return grants, nil
}
