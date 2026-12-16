package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Hedronite/simplex/internal/failure"
	"github.com/Hedronite/simplex/matrix"
)

type matrixFlags struct {
	rows string
}

func newMatrix() *cobra.Command {
	var f matrixFlags
	cmd := &cobra.Command{
		Use:   "matrix",
		Short: "Reduce multi-vantage reachability rows into a mesh document",
		Long: `Reduce a directory of row files into one simplex.matrix/v0 document.

--rows DIR is required. Every *.json file in DIR is read in lexical order.
A file is a JSON array of rows, one row object, or a simplex.probe/v0
document whose checks become rows (vantage, host, check kind as fabric,
result). Rows are reduced with the default strict-majority policy.

Prints the simplex.matrix/v0 document to stdout and writes no file.
Exit codes: 0 success, 3 usage or malformed input, 4 I/O error.`,
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runMatrix(&f, cmd.OutOrStdout())
		},
	}
	cmd.Flags().StringVar(&f.rows, "rows", "", "directory of row files (required)")
	return cmd
}

func runMatrix(f *matrixFlags, stdout io.Writer) error {
	if f.rows == "" {
		return failure.Config("matrix: --rows DIR is required")
	}
	rows, err := readMatrixRows(f.rows)
	if err != nil {
		return err
	}
	mesh := matrix.Reduce(rows, matrix.Policy{})
	if err := json.NewEncoder(stdout).Encode(mesh); err != nil {
		return failure.Runtime(err, "write matrix document to stdout")
	}
	return nil
}

func readMatrixRows(dir string) ([]matrix.Row, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, failure.Runtime(err, "read --rows directory %s", dir)
	}
	var rows []matrix.Row
	found := false
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		found = true
		path := filepath.Join(dir, entry.Name())
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, failure.Runtime(err, "read row file %s", path)
		}
		parsed, err := parseRowFile(raw)
		if err != nil {
			return nil, failure.Config("matrix: %s: %v", entry.Name(), err)
		}
		rows = append(rows, parsed...)
	}
	if !found {
		return nil, failure.Config("matrix: %s contains no *.json row files", dir)
	}
	return rows, nil
}

func parseRowFile(raw []byte) ([]matrix.Row, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, errors.New("empty file")
	}
	if trimmed[0] == '[' {
		return decodeRowArray(trimmed)
	}
	var head struct {
		APIVersion string `json:"apiVersion"`
	}
	if err := json.Unmarshal(trimmed, &head); err != nil {
		return nil, fmt.Errorf("invalid JSON: %w", err)
	}
	if head.APIVersion == "" {
		return decodeSingleRow(trimmed)
	}
	if head.APIVersion != "simplex.probe/v0" {
		return nil, fmt.Errorf("unsupported apiVersion %q", head.APIVersion)
	}
	return probeRows(trimmed)
}

func decodeRowArray(raw []byte) ([]matrix.Row, error) {
	var rows []matrix.Row
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, fmt.Errorf("invalid row array: %w", err)
	}
	return rows, nil
}

func decodeSingleRow(raw []byte) ([]matrix.Row, error) {
	var row matrix.Row
	if err := json.Unmarshal(raw, &row); err != nil {
		return nil, fmt.Errorf("invalid row object: %w", err)
	}
	return []matrix.Row{row}, nil
}

func probeRows(raw []byte) ([]matrix.Row, error) {
	var doc struct {
		Vantage struct {
			ID string `json:"id"`
		} `json:"vantage"`
		Checks []struct {
			Host   string `json:"host"`
			Kind   string `json:"kind"`
			Result string `json:"result"`
		} `json:"checks"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("invalid probe document: %w", err)
	}
	if doc.Vantage.ID == "" {
		return nil, errors.New("probe document has no vantage.id")
	}
	if len(doc.Checks) == 0 {
		return nil, errors.New("probe document has no checks")
	}
	rows := make([]matrix.Row, 0, len(doc.Checks))
	for _, c := range doc.Checks {
		rows = append(rows, matrix.Row{
			Vantage: doc.Vantage.ID,
			Host:    c.Host,
			Fabric:  c.Kind,
			Result:  c.Result,
		})
	}
	return rows, nil
}
