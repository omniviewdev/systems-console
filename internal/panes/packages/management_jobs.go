package packages

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"
	"google.golang.org/protobuf/proto"
)

type jobRows []*v1.PackageJobReceipt

func (rows jobRows) Len() int             { return len(rows) }
func (rows jobRows) Key(index int) string { return jobRefKey(rows[index].GetRef()) }
func (rows jobRows) Cells(index int, cells []string) {
	job := rows[index]
	cells[0] = job.GetSelection().GetCanonicalName()
	if job.GetStorageQuarantined() {
		cells[0] = "Target unknown"
	}
	cells[1] = strings.TrimPrefix(job.GetPhase().String(), "PACKAGE_JOB_PHASE_")
	cells[2] = strings.TrimPrefix(job.GetSubmission().String(), "PACKAGE_JOB_SUBMISSION_")
}

func jobRefKey(ref *v1.PackageJobRef) string {
	if ref == nil {
		return ""
	}
	return ref.GetOwnerId() + "\x00" + ref.GetStoreEpoch() + "\x00" + ref.GetJobId()
}

func (model *Model) selectedJob() *v1.PackageJobReceipt {
	entries := model.management.jobsPage.GetJobs()
	if len(entries) == 0 {
		return nil
	}
	return entries[min(model.management.jobsTable.Index(), len(entries)-1)]
}

func (model *Model) listManagementJobs(cursor string) tea.Cmd {
	workspace := &model.management
	owner := workspace.discovery.GetOwner()
	if owner == nil || owner.GetOwnerId() == "" || owner.GetStoreEpoch() == "" {
		workspace.err = "Jobs unavailable: no configured authenticated durable owner; Console never starts an owner"
		return nil
	}
	api := workspace.api
	request := &v1.PackageJobsListRequest{
		OwnerId:    owner.GetOwnerId(),
		StoreEpoch: owner.GetStoreEpoch(),
		Cursor:     cursor,
		PageSize:   managementPageSize,
	}
	return model.managementCommand(managementListJobs, request, func(ctx context.Context) (proto.Message, error) {
		return api.ListPackageJobs(ctx, request)
	})
}

func (model *Model) acceptManagementSubmission(message *managementMsg) tea.Cmd {
	workspace := &model.management
	job, valid := message.result.(*v1.PackageJobReceipt)
	if message.err == nil && valid && job != nil && workspace.fits(job) &&
		sameOwner(
			job.GetIdentity().GetOwner(),
			workspace.recoveryOwner,
		) && job.GetIntentDigest() == workspace.recovery.GetIntentDigest() {
		workspace.possibleSubmission = job.GetStorageQuarantined()
		if !job.GetStorageQuarantined() {
			workspace.recovery, workspace.recoveryOwner = nil, nil
		}
		model.showSubmittedJobs()
		return model.acceptManagementJob(job, false)
	}
	var submissionError *client.PackageSubmissionError
	var status *client.Error
	if message.err != nil && errors.As(message.err, &status) && !errors.As(message.err, &submissionError) {
		// A typed, acknowledged rejection is not permission to replay an old approval.
		workspace.possibleSubmission = false
		workspace.recovery, workspace.recoveryOwner = nil, nil
		workspace.err = boundedSafe(message.err.Error(), maxMetadataBytes)
		return nil
	}
	model.showSubmittedJobs()
	workspace.possibleSubmission = true
	workspace.err = "possible_submission: acknowledgement unavailable. Use l for read-only key + digest lookup against the same owner. Never resubmit."
	return nil
}

func (model *Model) showSubmittedJobs() {
	workspace := &model.management
	workspace.stop()
	workspace.cataloguePage, workspace.updatesPage, workspace.jobsPage = nil, nil, nil
	model.subtab, model.providerView = subtabJobs, false
	model.viewEpoch++
}

func (model *Model) lookupPossibleSubmission() tea.Cmd {
	workspace := &model.management
	if !workspace.possibleSubmission || workspace.recovery == nil {
		workspace.err = "No unresolved submission key in this session; r lists retained jobs from the configured owner"
		return nil
	}
	if !sameOwner(workspace.recoveryOwner, workspace.discovery.GetOwner()) {
		workspace.err = "Read-only recovery disabled: configured owner/store differs from the original submission. Never replay or switch owners."
		return nil
	}
	api := workspace.api
	key := proto.CloneOf(workspace.recovery)
	request := &v1.PackageJobGetRequest{Lookup: &v1.PackageJobGetRequest_Key{Key: key}}
	return model.managementCommand(managementRecoverJob, request, func(ctx context.Context) (proto.Message, error) {
		return api.GetPackageJob(ctx, request)
	})
}

func (model *Model) acceptManagementJob(job *v1.PackageJobReceipt, recoveryLookup bool) tea.Cmd {
	workspace := &model.management
	if !sameOwner(job.GetIdentity().GetOwner(), workspace.discovery.GetOwner()) {
		workspace.err = "Job identity does not match the configured authenticated owner/store"
		return nil
	}
	if recoveryLookup && workspace.possibleSubmission && workspace.recovery != nil {
		if job.GetIntentDigest() != workspace.recovery.GetIntentDigest() {
			workspace.err = "Read-only lookup returned a different intent; original submission remains ambiguous"
			return nil
		}
		if !job.GetStorageQuarantined() {
			workspace.possibleSubmission = false
			workspace.recovery, workspace.recoveryOwner = nil, nil
		}
	}
	found := false
	for index, previous := range workspace.jobsPage.GetJobs() {
		if jobRefKey(previous.GetRef()) != jobRefKey(job.GetRef()) {
			continue
		}
		if job.GetSequence() < previous.GetSequence() {
			return model.pollSelectedJob()
		}
		retained := proto.Size(
			workspace.jobsPage,
		) - proto.Size(
			previous,
		) + proto.Size(
			job,
		) + proto.Size(
			workspace.discovery,
		)
		if retained > managementMaxBytes {
			workspace.err = "Job replacement exceeds retained UI byte budget"
			return nil
		}
		workspace.jobsPage.Jobs[index], found = job, true
		break
	}
	if !found {
		workspace.jobsPage = &v1.PackageJobsPage{
			Owner: job.GetIdentity().GetOwner(),
			Jobs:  []*v1.PackageJobReceipt{job},
		}
	}
	workspace.jobsTable.Sync(jobRows(workspace.jobsPage.GetJobs()))
	return model.pollSelectedJob()
}

type managementPollMsg struct {
	ref          *v1.PackageJobRef
	sessionEpoch uint64
	viewEpoch    viewEpoch
	pollEpoch    uint64
}

func activeJob(job *v1.PackageJobReceipt) bool {
	if job.GetStorageQuarantined() {
		return false
	}
	switch job.GetPhase() {
	case v1.PackageJobPhase_PACKAGE_JOB_PHASE_ADMITTED, v1.PackageJobPhase_PACKAGE_JOB_PHASE_PREPARING,
		v1.PackageJobPhase_PACKAGE_JOB_PHASE_APPLYING, v1.PackageJobPhase_PACKAGE_JOB_PHASE_VERIFYING:
		return true
	case v1.PackageJobPhase_PACKAGE_JOB_PHASE_UNSPECIFIED, v1.PackageJobPhase_PACKAGE_JOB_PHASE_COMPLETED,
		v1.PackageJobPhase_PACKAGE_JOB_PHASE_INDETERMINATE:
		return false
	}
	return false
}

// This timer belongs to one visible job. Closing, changing tabs or hosts cancels it.
func (model *Model) pollSelectedJob() tea.Cmd {
	workspace := &model.management
	workspace.stopPoll()
	job := model.selectedJob()
	if !model.active || model.subtab != subtabJobs || model.ctx == nil || workspace.loading || !activeJob(job) ||
		!sameOwner(job.GetIdentity().GetOwner(), workspace.discovery.GetOwner()) {
		return nil
	}
	ctx, cancel := context.WithCancel(model.ctx)
	workspace.pollCancel = cancel
	message := managementPollMsg{
		ref: proto.CloneOf(job.GetRef()), sessionEpoch: model.sessionEpoch,
		viewEpoch: model.viewEpoch, pollEpoch: workspace.pollEpoch,
	}
	return func() tea.Msg {
		timer := time.NewTimer(managementPollInterval)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return nil
		case <-timer.C:
			return message
		}
	}
}

func (model *Model) acceptManagementPoll(message *managementPollMsg) tea.Cmd {
	workspace := &model.management
	if !model.active || model.subtab != subtabJobs || message.sessionEpoch != model.sessionEpoch ||
		message.viewEpoch != model.viewEpoch || message.pollEpoch != workspace.pollEpoch || workspace.loading ||
		jobRefKey(message.ref) != jobRefKey(model.selectedJob().GetRef()) || !activeJob(model.selectedJob()) {
		return nil
	}
	api := workspace.api
	request := &v1.PackageJobGetRequest{Lookup: &v1.PackageJobGetRequest_Ref{Ref: message.ref}}
	return model.managementCommand(managementGetJob, request, func(ctx context.Context) (proto.Message, error) {
		return api.GetPackageJob(ctx, request)
	})
}

func outputSummary(output *v1.PackageJobOutput) string {
	if output == nil {
		return valueNotObserved
	}
	return fmt.Sprintf(
		"stdout %d B · stderr %d B · retained %d B · discarded %d B · truncated %t · drainage complete %t",
		output.GetStdoutBytes(),
		output.GetStderrBytes(),
		output.GetRetainedBytes(),
		output.GetDiscardedBytes(),
		output.GetTruncated(),
		output.GetComplete(),
	)
}
