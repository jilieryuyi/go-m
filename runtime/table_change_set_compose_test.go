package runtime

import "testing"

func TestComposeTableChangeSets(t *testing.T) {
	row := func(id int64) Value {
		return mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(id)})
	}
	tests := []struct {
		name string
		changes []*TableChangeSet
		wantAdded []string
		wantRemoved []string
		wantOperation string
		wantErr bool
	}{
		{
			name: "insert then replace",
			changes: []*TableChangeSet{
				{BaseVersion: 1, TargetVersion: 2, Operation: "InsertRows", AddedRows: []Value{row(2)}},
				{BaseVersion: 2, TargetVersion: 3, Operation: "ReplaceRows", AddedRows: []Value{row(3)}, RemovedRows: []Value{row(1)}},
			},
			wantAdded: []string{"[id = 2]", "[id = 3]"}, wantRemoved: []string{"[id = 1]"}, wantOperation: "ReplaceRows",
		},
		{
			name: "insert then remove same row remains cancelling pair",
			changes: []*TableChangeSet{
				{BaseVersion: 4, TargetVersion: 5, Operation: "InsertRows", AddedRows: []Value{row(7)}},
				{BaseVersion: 5, TargetVersion: 6, Operation: "RemoveRows", RemovedRows: []Value{row(7)}},
			},
			wantAdded: []string{"[id = 7]"}, wantRemoved: []string{"[id = 7]"}, wantOperation: "ReplaceRows",
		},
		{
			name: "remove then insert",
			changes: []*TableChangeSet{
				{BaseVersion: 8, TargetVersion: 9, Operation: "RemoveRows", RemovedRows: []Value{row(1)}},
				{BaseVersion: 9, TargetVersion: 10, Operation: "InsertRows", AddedRows: []Value{row(1)}},
			},
			wantAdded: []string{"[id = 1]"}, wantRemoved: []string{"[id = 1]"}, wantOperation: "ReplaceRows",
		},
		{
			name: "empty chain rejected",
			changes: nil, wantErr: true,
		},
		{
			name: "nil element rejected",
			changes: []*TableChangeSet{nil}, wantErr: true,
		},
		{
			name: "version gap rejected",
			changes: []*TableChangeSet{
				{BaseVersion: 1, TargetVersion: 2, Operation: "InsertRows", AddedRows: []Value{row(2)}},
				{BaseVersion: 3, TargetVersion: 4, Operation: "RemoveRows", RemovedRows: []Value{row(1)}},
			},
			wantErr: true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := ComposeTableChangeSets(test.changes...)
			if (err != nil) != test.wantErr {
				t.Fatalf("ComposeTableChangeSets() error = %v, wantErr %v", err, test.wantErr)
			}
			if test.wantErr { return }
			if got.Operation != test.wantOperation {
				t.Fatalf("operation = %q, want %q", got.Operation, test.wantOperation)
			}
			if len(got.AddedRows) != len(test.wantAdded) || len(got.RemovedRows) != len(test.wantRemoved) {
				t.Fatalf("delta sizes = %d/%d, want %d/%d", len(got.AddedRows), len(got.RemovedRows), len(test.wantAdded), len(test.wantRemoved))
			}
			for i, want := range test.wantAdded {
				if got.AddedRows[i].String() != want { t.Errorf("added[%d] = %s, want %s", i, got.AddedRows[i].String(), want) }
			}
			for i, want := range test.wantRemoved {
				if got.RemovedRows[i].String() != want { t.Errorf("removed[%d] = %s, want %s", i, got.RemovedRows[i].String(), want) }
			}
			if err := got.Validate(); err != nil { t.Fatalf("composed ChangeSet invalid: %v", err) }
		})
	}
}

func TestComposeTableChangeSetsOwnsOutputAndPreservesInputs(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	first := &TableChangeSet{BaseVersion: 1, TargetVersion: 2, Operation: "InsertRows", AddedRows: []Value{row}}
	second := &TableChangeSet{BaseVersion: 2, TargetVersion: 3, Operation: "RemoveRows", RemovedRows: []Value{row}}
	got, err := ComposeTableChangeSets(first, second)
	if err != nil { t.Fatal(err) }
	got.AddedRows[0] = NullValue()
	if first.AddedRows[0].String() != "[id = 1]" { t.Fatal("composition mutated its input") }
	if second.RemovedRows[0].String() != "[id = 1]" { t.Fatal("composition mutated its input") }
}
