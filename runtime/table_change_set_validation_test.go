package runtime

import "testing"

func TestTableChangeSetValidate(t *testing.T) {
	validRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	tests := []struct {
		name string
		change *TableChangeSet
		wantErr bool
	}{
		{"insert", &TableChangeSet{BaseVersion: 1, TargetVersion: 2, Operation: "InsertRows", AddedRows: []Value{validRow}}, false},
		{"remove", &TableChangeSet{BaseVersion: 2, TargetVersion: 3, Operation: "RemoveRows", RemovedRows: []Value{validRow}}, false},
		{"replace", &TableChangeSet{BaseVersion: 3, TargetVersion: 4, Operation: "ReplaceRows", AddedRows: []Value{validRow}, RemovedRows: []Value{validRow}}, false},
		{"nil", nil, true},
		{"zero base", &TableChangeSet{TargetVersion: 2, Operation: "InsertRows", AddedRows: []Value{validRow}}, true},
		{"non increasing", &TableChangeSet{BaseVersion: 2, TargetVersion: 2, Operation: "InsertRows", AddedRows: []Value{validRow}}, true},
		{"unknown operation", &TableChangeSet{BaseVersion: 1, TargetVersion: 2, Operation: "Append", AddedRows: []Value{validRow}}, true},
		{"insert without rows", &TableChangeSet{BaseVersion: 1, TargetVersion: 2, Operation: "InsertRows"}, true},
		{"insert with removals", &TableChangeSet{BaseVersion: 1, TargetVersion: 2, Operation: "InsertRows", AddedRows: []Value{validRow}, RemovedRows: []Value{validRow}}, true},
		{"remove without rows", &TableChangeSet{BaseVersion: 1, TargetVersion: 2, Operation: "RemoveRows"}, true},
		{"replace without rows", &TableChangeSet{BaseVersion: 1, TargetVersion: 2, Operation: "ReplaceRows"}, true},
		{"non record added", &TableChangeSet{BaseVersion: 1, TargetVersion: 2, Operation: "InsertRows", AddedRows: []Value{NumberFromInt64(1)}}, true},
		{"non record removed", &TableChangeSet{BaseVersion: 1, TargetVersion: 2, Operation: "RemoveRows", RemovedRows: []Value{NullValue()}}, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := test.change.Validate()
			if (err != nil) != test.wantErr {
				t.Fatalf("Validate() error = %v, wantErr %v", err, test.wantErr)
			}
		})
	}
}
