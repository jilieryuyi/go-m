package runtime

import (
	"errors"
	"testing"
)

func TestTableStandardLibraryImplementationsRejectMissingRequiredArguments(t *testing.T) {
	tests := []struct {
		name string
		call func() error
	}{
		{name: "Table.ToRows", call: func() error { _, err := tableToRows(nil, nil); return err }},
		{name: "Table.ToColumns", call: func() error { _, err := tableToColumns(nil, nil); return err }},
		{name: "Table.FromRows", call: func() error { _, err := tableFromRows(nil, nil); return err }},
		{name: "Table.FromColumns", call: func() error { _, err := tableFromColumns(nil, nil); return err }},
		{name: "Table.HasColumns", call: func() error { _, err := tableHasColumns(nil, nil); return err }},
		{name: "Table.ColumnsOfType", call: func() error { _, err := tableColumnsOfType(nil, nil); return err }},
		{name: "Table.Schema", call: func() error { _, err := tableSchema(nil, nil); return err }},
		{name: "Table.TransformColumnTypes", call: func() error { _, err := tableTransformColumnTypes(nil, nil); return err }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := test.call()
			if !errors.Is(err, ErrInvalidArity) {
				t.Fatalf("error = %v, want ErrInvalidArity", err)
			}
		})
	}
}

func TestAdditionalTableImplementationsClassifyMissingArguments(t *testing.T) {
	tests := []struct {
		name string
		call func() error
	}{
		{name: "Table.First", call: func() error { _, err := tableFirst(nil, nil, nil); return err }},
		{name: "Table.Last", call: func() error { _, err := tableLast(nil, nil, nil); return err }},
		{name: "Table.StopFolding", call: func() error { _, err := tableStopFolding(nil, nil); return err }},
		{name: "Table.View", call: func() error { _, err := tableView(nil, nil); return err }},
		{name: "Table.Sort", call: func() error { _, err := tableSort(nil, nil); return err }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := test.call()
			if !errors.Is(err, ErrInvalidArity) {
				t.Fatalf("error = %v, want ErrInvalidArity", err)
			}
		})
	}
}
