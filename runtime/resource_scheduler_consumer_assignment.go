package runtime

import (
	"fmt"
	"sort"
)

// ResourceRecoveryTaskConsumerAssignment is a deterministic snapshot of task
// ownership for one consumer group. Slices are sorted and detached.
type ResourceRecoveryTaskConsumerAssignment struct {
	GroupID string
	Epoch uint64
	TasksByConsumer map[string][]string
}

// ResourceRecoveryTaskConsumerAssignmentDelta describes cooperative changes
// required by one consumer between two assignment epochs.
type ResourceRecoveryTaskConsumerAssignmentDelta struct {
	Revoke []string
	Grant []string
}

// ResourceRecoveryTaskConsumerAssignmentPlan is the result of a pure planning
// operation. It does not acquire leases or execute revoke/grant callbacks.
type ResourceRecoveryTaskConsumerAssignmentPlan struct {
	Assignment ResourceRecoveryTaskConsumerAssignment
	Deltas map[string]ResourceRecoveryTaskConsumerAssignmentDelta
	MovedTasks []string
}

// PlanResourceRecoveryTaskConsumerAssignment computes a balanced assignment.
// Existing ownership is retained where possible; only tasks necessary to
// satisfy the new membership and balance quotas are moved. All tie breaks are
// lexical, making identical inputs produce identical plans.
func PlanResourceRecoveryTaskConsumerAssignment(
	groupID string,
	epoch uint64,
	consumers, tasks []string,
	previous *ResourceRecoveryTaskConsumerAssignment,
) (ResourceRecoveryTaskConsumerAssignmentPlan, error) {
	if groupID == "" { return ResourceRecoveryTaskConsumerAssignmentPlan{}, fmt.Errorf("consumer group ID must not be empty") }
	if epoch == 0 { return ResourceRecoveryTaskConsumerAssignmentPlan{}, fmt.Errorf("assignment epoch must be positive") }
	members, err := uniqueSortedIDs("consumer", consumers)
	if err != nil { return ResourceRecoveryTaskConsumerAssignmentPlan{}, err }
	taskIDs, err := uniqueSortedIDs("task", tasks)
	if err != nil { return ResourceRecoveryTaskConsumerAssignmentPlan{}, err }
	if len(taskIDs) > 0 && len(members) == 0 { return ResourceRecoveryTaskConsumerAssignmentPlan{}, fmt.Errorf("cannot assign tasks without consumers") }
	if previous != nil {
		if previous.GroupID != groupID { return ResourceRecoveryTaskConsumerAssignmentPlan{}, fmt.Errorf("previous assignment group %q does not match %q", previous.GroupID, groupID) }
		if epoch <= previous.Epoch { return ResourceRecoveryTaskConsumerAssignmentPlan{}, fmt.Errorf("assignment epoch %d must exceed previous epoch %d", epoch, previous.Epoch) }
	}

	assignment := ResourceRecoveryTaskConsumerAssignment{GroupID:groupID, Epoch:epoch, TasksByConsumer:make(map[string][]string,len(members))}
	deltas := make(map[string]ResourceRecoveryTaskConsumerAssignmentDelta,len(members))
	for _, member := range members {
		assignment.TasksByConsumer[member] = []string{}
		deltas[member] = ResourceRecoveryTaskConsumerAssignmentDelta{Revoke:[]string{}, Grant:[]string{}}
	}
	allowed := make(map[string]bool,len(taskIDs))
	for _, task := range taskIDs { allowed[task] = true }
	assigned := make(map[string]string,len(taskIDs))
	loads := make(map[string]int,len(members))
	quotas := make(map[string]int,len(members))
	if len(members)>0 {
		base, extra := len(taskIDs)/len(members), len(taskIDs)%len(members)
		for i, member := range members { quotas[member]=base; if i<extra { quotas[member]++ } }
	}

	// Retain valid prior ownership up to each member's target quota.
	if previous != nil {
		oldMembers := make([]string,0,len(previous.TasksByConsumer))
		for member := range previous.TasksByConsumer { oldMembers=append(oldMembers,member) }
		sort.Strings(oldMembers)
		for _, member := range oldMembers {
			if _, active := quotas[member]; !active { continue }
			oldTasks := append([]string(nil),previous.TasksByConsumer[member]...)
			sort.Strings(oldTasks)
			for _, task := range oldTasks {
				if !allowed[task] || assigned[task]!="" || loads[member]>=quotas[member] { continue }
				assigned[task]=member
				loads[member]++
			}
		}
	}
	// Assign new or displaced tasks to the least-loaded eligible member.
	for _, task := range taskIDs {
		if assigned[task]!="" { continue }
		best := ""
		for _, member := range members {
			if best=="" || loads[member]<loads[best] { best=member }
		}
		if best=="" { return ResourceRecoveryTaskConsumerAssignmentPlan{}, fmt.Errorf("no eligible consumer for task %q",task) }
		assigned[task]=best
		loads[best]++
	}
	for task, member := range assigned { assignment.TasksByConsumer[member]=append(assignment.TasksByConsumer[member],task) }
	for _, member := range members { sort.Strings(assignment.TasksByConsumer[member]) }

	oldOwner := make(map[string]string)
	if previous != nil {
		oldMembers := make([]string,0,len(previous.TasksByConsumer))
		for member := range previous.TasksByConsumer {
			if member == "" { return ResourceRecoveryTaskConsumerAssignmentPlan{}, fmt.Errorf("previous assignment contains empty consumer ID") }
			oldMembers=append(oldMembers,member)
		}
		sort.Strings(oldMembers)
		for _, member := range oldMembers {
			if _, exists := deltas[member]; !exists {
				deltas[member] = ResourceRecoveryTaskConsumerAssignmentDelta{Revoke:[]string{}, Grant:[]string{}}
			}
			for _, task := range previous.TasksByConsumer[member] {
				if task == "" { return ResourceRecoveryTaskConsumerAssignmentPlan{}, fmt.Errorf("previous assignment contains empty task ID") }
				if oldOwner[task] != "" { return ResourceRecoveryTaskConsumerAssignmentPlan{}, fmt.Errorf("previous assignment duplicates task %q",task) }
				oldOwner[task]=member
			}
		}
	}
	moved := make([]string,0)
	for _, task := range taskIDs {
		newMember := assigned[task]
		oldMember := oldOwner[task]
		if oldMember!="" && oldMember!=newMember {
			delta:=deltas[oldMember]
			delta.Revoke=append(delta.Revoke,task)
			deltas[oldMember]=delta
			moved=append(moved,task)
		}
		if oldMember!=newMember {
			delta:=deltas[newMember]
			delta.Grant=append(delta.Grant,task)
			deltas[newMember]=delta
		}
	}
	// Revoke tasks removed from the desired task set, even when their previous
	// owner remains an active consumer.
	for task, oldMember := range oldOwner {
		if !allowed[task] {
			delta:=deltas[oldMember]
			delta.Revoke=append(delta.Revoke,task)
			deltas[oldMember]=delta
		}
	}
	for member, delta := range deltas {
		sort.Strings(delta.Revoke); sort.Strings(delta.Grant); deltas[member]=delta
	}
	return ResourceRecoveryTaskConsumerAssignmentPlan{
		Assignment:assignment, Deltas:deltas, MovedTasks:moved,
	},nil
}

func uniqueSortedIDs(kind string, values []string) ([]string,error) {
	seen:=make(map[string]struct{},len(values))
	out:=make([]string,0,len(values))
	for _, value := range values {
		if value=="" { return nil,fmt.Errorf("%s ID must not be empty",kind) }
		if _,ok:=seen[value]; ok { return nil,fmt.Errorf("duplicate %s ID %q",kind,value) }
		seen[value]=struct{}{}
		out=append(out,value)
	}
	sort.Strings(out)
	return out,nil
}
