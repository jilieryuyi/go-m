package runtime

import (
	"fmt"
	"reflect"
	"testing"
)

func TestCooperativeAssignmentRetainsOwnershipAndBalances(t *testing.T) {
	previous:=&ResourceRecoveryTaskConsumerAssignment{
		GroupID:"g", Epoch:4,
		TasksByConsumer:map[string][]string{
			"c1":{"t1","t2","t3"},
			"c2":{"t4"},
		},
	}
	plan,err:=PlanResourceRecoveryTaskConsumerAssignment("g",5,[]string{"c1","c2"},[]string{"t1","t2","t3","t4","t5","t6"},previous)
	if err!=nil { t.Fatal(err) }
	if !reflect.DeepEqual(plan.Assignment.TasksByConsumer["c1"],[]string{"t1","t2","t3"}) { t.Fatalf("c1 assignment=%v",plan.Assignment.TasksByConsumer["c1"]) }
	if !reflect.DeepEqual(plan.Assignment.TasksByConsumer["c2"],[]string{"t4","t5","t6"}) { t.Fatalf("c2 assignment=%v",plan.Assignment.TasksByConsumer["c2"]) }
	if len(plan.MovedTasks)!=0 { t.Fatalf("unexpected moves: %v",plan.MovedTasks) }
	if !reflect.DeepEqual(plan.Deltas["c2"].Grant,[]string{"t5","t6"}) { t.Fatalf("c2 grants=%v",plan.Deltas["c2"].Grant) }
}

func TestCooperativeAssignmentMembershipChangeMinimizesMoves(t *testing.T) {
	previous:=&ResourceRecoveryTaskConsumerAssignment{
		GroupID:"g", Epoch:1,
		TasksByConsumer:map[string][]string{
			"a":{"1","2","3","4"},
			"b":{"5","6","7","8"},
		},
	}
	plan,err:=PlanResourceRecoveryTaskConsumerAssignment("g",2,[]string{"a","b","c"},[]string{"1","2","3","4","5","6","7","8"},previous)
	if err!=nil { t.Fatal(err) }
	if len(plan.MovedTasks)!=2 { t.Fatalf("moved=%v, want 2 tasks",plan.MovedTasks) }
	for _,member:=range []string{"a","b","c"} {
		if got:=len(plan.Assignment.TasksByConsumer[member]); got!=2 && got!=3 { t.Fatalf("%s load=%d, want 2 or 3",member,got) }
	}
	if len(plan.Deltas["c"].Grant)!=2 { t.Fatalf("new member grants=%v",plan.Deltas["c"].Grant) }
}

func TestCooperativeAssignmentRevokesDepartedConsumer(t *testing.T) {
	previous:=&ResourceRecoveryTaskConsumerAssignment{
		GroupID:"g", Epoch:1,
		TasksByConsumer:map[string][]string{"departed":{"a","b","c","d"}},
	}
	plan,err:=PlanResourceRecoveryTaskConsumerAssignment("g",2,[]string{"active"},[]string{"a","b","c","d"},previous)
	if err!=nil { t.Fatal(err) }
	if len(plan.Deltas["departed"].Revoke)!=4 { t.Fatalf("departed revokes=%v",plan.Deltas["departed"].Revoke) }
	if len(plan.Deltas["active"].Grant)!=4 { t.Fatalf("active grants=%v",plan.Deltas["active"].Grant) }
}

func TestCooperativeAssignmentDeterministicAndValidatesInputs(t *testing.T) {
	first,err:=PlanResourceRecoveryTaskConsumerAssignment("g",1,[]string{"b","a"},[]string{"z","x","y"},nil)
	if err!=nil { t.Fatal(err) }
	second,err:=PlanResourceRecoveryTaskConsumerAssignment("g",1,[]string{"a","b"},[]string{"y","z","x"},nil)
	if err!=nil { t.Fatal(err) }
	if !reflect.DeepEqual(first.Assignment.TasksByConsumer,second.Assignment.TasksByConsumer) { t.Fatalf("plans differ: %v vs %v",first.Assignment.TasksByConsumer,second.Assignment.TasksByConsumer) }
	if _,err:=PlanResourceRecoveryTaskConsumerAssignment("g",1,[]string{"a","a"},[]string{"t"},nil); err==nil { t.Fatal("duplicate consumer accepted") }
	if _,err:=PlanResourceRecoveryTaskConsumerAssignment("g",1,[]string{"a"},[]string{"t","t"},nil); err==nil { t.Fatal("duplicate task accepted") }
	if _,err:=PlanResourceRecoveryTaskConsumerAssignment("g",1,nil,[]string{"t"},nil); err==nil { t.Fatal("tasks assigned without members") }
}

func TestCooperativeAssignmentRevokesRemovedTasks(t *testing.T) {
	previous:=&ResourceRecoveryTaskConsumerAssignment{
		GroupID:"g", Epoch:1,
		TasksByConsumer:map[string][]string{"active":{"keep","remove"}},
	}
	plan,err:=PlanResourceRecoveryTaskConsumerAssignment("g",2,[]string{"active"},[]string{"keep"},previous)
	if err!=nil { t.Fatal(err) }
	if !reflect.DeepEqual(plan.Deltas["active"].Revoke,[]string{"remove"}) { t.Fatalf("revokes=%v",plan.Deltas["active"].Revoke) }
	if len(plan.Deltas["active"].Grant)!=0 { t.Fatalf("unexpected grants=%v",plan.Deltas["active"].Grant) }
}

func TestCooperativeAssignmentRejectsCorruptPreviousSnapshot(t *testing.T) {
	previous:=&ResourceRecoveryTaskConsumerAssignment{
		GroupID:"g", Epoch:1,
		TasksByConsumer:map[string][]string{"a":{"same"},"b":{"same"}},
	}
	if _,err:=PlanResourceRecoveryTaskConsumerAssignment("g",2,[]string{"a","b"},[]string{"same"},previous); err==nil {
		t.Fatal("duplicate prior ownership was accepted")
	}
}

func TestCooperativeAssignmentPropertiesAcrossMembershipSizes(t *testing.T) {
	for memberCount:=1; memberCount<=8; memberCount++ {
		for taskCount:=0; taskCount<=31; taskCount++ {
			members:=make([]string,memberCount)
			for i:=range members { members[i]=fmt.Sprintf("consumer-%02d",i) }
			tasks:=make([]string,taskCount)
			for i:=range tasks { tasks[i]=fmt.Sprintf("task-%03d",i) }
			plan,err:=PlanResourceRecoveryTaskConsumerAssignment("property",1,members,tasks,nil)
			if err!=nil { t.Fatalf("members=%d tasks=%d: %v",memberCount,taskCount,err) }
			seen:=make(map[string]bool,taskCount)
			minLoad,maxLoad:=taskCount,0
			total:=0
			for _,member:=range members {
				assigned:=plan.Assignment.TasksByConsumer[member]
				total+=len(assigned)
				if len(assigned)<minLoad { minLoad=len(assigned) }
				if len(assigned)>maxLoad { maxLoad=len(assigned) }
				for _,task:=range assigned {
					if seen[task] { t.Fatalf("task %q assigned more than once",task) }
					seen[task]=true
				}
			}
			if total!=taskCount || len(seen)!=taskCount { t.Fatalf("members=%d tasks=%d assigned=%d unique=%d",memberCount,taskCount,total,len(seen)) }
			if maxLoad-minLoad>1 { t.Fatalf("unbalanced: members=%d tasks=%d loads=%d..%d",memberCount,taskCount,minLoad,maxLoad) }
		}
	}
}
