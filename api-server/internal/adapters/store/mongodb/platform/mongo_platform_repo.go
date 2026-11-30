package platform

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	platformdomain "github.com/maple52046/swallow/internal/core/platform/domain"
	"github.com/maple52046/swallow/internal/shared/secret"
)

type platformDoc struct {
	ID                 string `bson:"_id"`
	SiteID             string `bson:"siteId"`
	Name               string `bson:"name"`
	Type               string `bson:"type"`
	IntegrationID      string `bson:"integrationId,omitempty"`
	OwnedIntegrationID string `bson:"ownedIntegrationId,omitempty"`
	GPUStackOwner      string `bson:"gpuStackOwner"`
	// MonitoringLinks is omitempty so documents written before the field existed — and
	// platforms that never had links — decode as nil, which toPlatform turns into [].
	MonitoringLinks []monitoringLinkDoc `bson:"monitoringLinks,omitempty"`
	// GPUOperator is absent on every Platform swallow never managed an operator on.
	GPUOperator *gpuOperatorDoc `bson:"gpuOperator,omitempty"`
	// Omnistat is absent on every Platform swallow never installed Omnistat on.
	Omnistat *omnistatDoc `bson:"omnistat,omitempty"`
	// DeviceMetricsExporter is absent on every Platform swallow never installed the exporter on.
	DeviceMetricsExporter *deviceMetricsExporterDoc `bson:"deviceMetricsExporter,omitempty"`
	// ContainerRuntime is absent when the Slurm container runtime feature is off.
	ContainerRuntime string `bson:"containerRuntime,omitempty"`
	// GPUDriver is absent when the user requested no driver options.
	GPUDriver *gpuDriverDoc `bson:"gpuDriver,omitempty"`
	// GPUGresType is absent when the Slurm GRES type is derived from the GPU architecture.
	GPUGresType string `bson:"gpuGresType,omitempty"`
	// OCIContainers and PMIx are absent (false) when the Slurm features are off.
	OCIContainers bool `bson:"ociContainers,omitempty"`
	PMIx          bool `bson:"pmix,omitempty"`
	// MemberTemplates is absent until a deployment installs a member from a Deployment Template.
	MemberTemplates []memberTemplateDoc `bson:"memberTemplates,omitempty"`
	// Spec, Generation, and Status are absent on a Platform recorded before Platforms had a spec.
	Spec       *platformSpecDoc   `bson:"spec,omitempty"`
	Generation int64              `bson:"generation,omitempty"`
	Status     *platformStatusDoc `bson:"status,omitempty"`
	Sync       platformSync       `bson:"sync"`
	CreatedAt  time.Time          `bson:"createdAt"`
	UpdatedAt  time.Time          `bson:"updatedAt"`
}

// memberTemplateDoc is the template one member was installed from.
type memberTemplateDoc struct {
	ServerID   string    `bson:"serverId"`
	TemplateID string    `bson:"templateId"`
	Digest     string    `bson:"digest"`
	DeployedAt time.Time `bson:"deployedAt"`
}

// RecordMemberTemplates implements platformdomain.MemberTemplateRecorder: each record replaces the
// member's previous one, and the others are kept.
func (r *MongoPlatformRepo) RecordMemberTemplates(ctx context.Context, platformID string, records []platformdomain.MemberTemplateRecord) error {
	if len(records) == 0 {
		return nil
	}
	ids := make([]string, 0, len(records))
	docs := make([]memberTemplateDoc, 0, len(records))
	for _, record := range records {
		ids = append(ids, record.ServerID)
		if record.TemplateID != "" {
			docs = append(docs, memberTemplateDoc{ServerID: record.ServerID, TemplateID: record.TemplateID, Digest: record.Digest, DeployedAt: record.DeployedAt})
		}
	}
	pulled, err := r.col.UpdateOne(ctx, bson.M{"_id": platformID},
		bson.M{"$pull": bson.M{"memberTemplates": bson.M{"serverId": bson.M{"$in": ids}}}})
	if err != nil {
		return err
	}
	if len(docs) == 0 {
		if pulled.MatchedCount == 0 {
			return platformdomain.ErrPlatformNotFound
		}
		return nil
	}
	result, err := r.col.UpdateOne(ctx, bson.M{"_id": platformID},
		bson.M{"$push": bson.M{"memberTemplates": bson.M{"$each": docs}}})
	if err != nil {
		return err
	}
	if result.MatchedCount == 0 {
		return platformdomain.ErrPlatformNotFound
	}
	return nil
}

func toMemberTemplates(docs []memberTemplateDoc) []platformdomain.MemberTemplateRecord {
	records := make([]platformdomain.MemberTemplateRecord, 0, len(docs))
	for _, doc := range docs {
		records = append(records, platformdomain.MemberTemplateRecord{ServerID: doc.ServerID, TemplateID: doc.TemplateID, Digest: doc.Digest, DeployedAt: doc.DeployedAt})
	}
	return records
}

// gpuDriverDoc persists the user's amdgpu driver intent.
type gpuDriverDoc struct {
	ModuleOptions map[string]string `bson:"moduleOptions,omitempty"`
}

func toGPUDriverDoc(settings platformdomain.GPUDriverSettings) *gpuDriverDoc {
	if settings.Empty() {
		return nil
	}
	return &gpuDriverDoc{ModuleOptions: settings.ModuleOptions}
}

func toGPUDriver(doc *gpuDriverDoc) platformdomain.GPUDriverSettings {
	if doc == nil {
		return platformdomain.GPUDriverSettings{}
	}
	return platformdomain.GPUDriverSettings{ModuleOptions: doc.ModuleOptions}
}

// omnistatDoc persists the swallow-managed Omnistat record. lastWorkflowId is the fence
// UpdateOmnistatState and SetHardwareCounterNodes match on. installMethod is empty on records
// written before the native method existed, which all used the container method; hardwareCounters is
// missing on records written before the counters existed, which asked for none.
type omnistatDoc struct {
	Enabled               bool                 `bson:"enabled"`
	Version               string               `bson:"version"`
	InstallMethod         string               `bson:"installMethod,omitempty"`
	ObservabilityServerID string               `bson:"observabilityServerId"`
	State                 string               `bson:"state"`
	HardwareCounters      *hardwareCountersDoc `bson:"hardwareCounters,omitempty"`
	LastWorkflowID        string               `bson:"lastWorkflowId"`
	UpdatedAt             time.Time            `bson:"updatedAt"`
}

// hardwareCountersDoc persists the record's hardware counters: the deployment's request and the
// nodes the install reported, which SetHardwareCounterNodes replaces as a whole.
type hardwareCountersDoc struct {
	Requested bool                     `bson:"requested"`
	Nodes     []hardwareCounterNodeDoc `bson:"nodes"`
}

// hardwareCounterNodeDoc is one compute node's outcome; reason is empty while it collects.
type hardwareCounterNodeDoc struct {
	ServerID string `bson:"serverId"`
	State    string `bson:"state"`
	Reason   string `bson:"reason,omitempty"`
}

// deviceMetricsExporterDoc persists the swallow-managed Device Metrics Exporter record.
// lastWorkflowId is the fence UpdateDeviceMetricsExporterState and
// UpdateDeviceMetricsExporterGPUIdentity match on; gpuIdentity is empty until an install reported it.
type deviceMetricsExporterDoc struct {
	Enabled               bool      `bson:"enabled"`
	Version               string    `bson:"version"`
	InstallMethod         string    `bson:"installMethod"`
	ObservabilityServerID string    `bson:"observabilityServerId"`
	State                 string    `bson:"state"`
	GPUIdentity           string    `bson:"gpuIdentity,omitempty"`
	LastWorkflowID        string    `bson:"lastWorkflowId"`
	UpdatedAt             time.Time `bson:"updatedAt"`
}

// gpuOperatorDoc persists the swallow-managed GPU Operator record. lastWorkflowId is the fence
// UpdateGPUOperatorState and RecordRemediationOutcome match on; remediationOutcome is absent until
// a run reported one.
type gpuOperatorDoc struct {
	Enabled            bool                   `bson:"enabled"`
	Version            string                 `bson:"version"`
	AllocationMode     string                 `bson:"allocationMode"`
	DRADriverVersion   string                 `bson:"draDriverVersion,omitempty"`
	ResourceNaming     string                 `bson:"resourceNaming"`
	NodeLabeller       bool                   `bson:"nodeLabeller"`
	MetricsExporter    bool                   `bson:"metricsExporter"`
	State              string                 `bson:"state"`
	LastWorkflowID     string                 `bson:"lastWorkflowId"`
	UpdatedAt          time.Time              `bson:"updatedAt"`
	RemediationOutcome *remediationOutcomeDoc `bson:"remediationOutcome,omitempty"`
}

// remediationOutcomeDoc persists a GPU Operator run's Auto Node Remediation outcome.
type remediationOutcomeDoc struct {
	Active                   bool      `bson:"active"`
	VirtualFunctionServerIDs []string  `bson:"virtualFunctionServerIds"`
	ReportedAt               time.Time `bson:"reportedAt"`
}

// monitoringLinkDoc persists one user-registered Monitoring Link.
type monitoringLinkDoc struct {
	Name string `bson:"name"`
	URL  string `bson:"url"`
}

type platformSync struct {
	LastStartedAt   *time.Time `bson:"lastStartedAt,omitempty"`
	LastSucceededAt *time.Time `bson:"lastSucceededAt,omitempty"`
	LastError       string     `bson:"lastError,omitempty"`
	MemberCount     int        `bson:"memberCount"`
	MatchedCount    int        `bson:"matchedCount"`
}

type MongoPlatformRepo struct {
	col *mongo.Collection
	// sealer seals the inline user data a Platform spec may carry; nil refuses to store any.
	sealer *secret.Sealer
}

// NewMongoPlatformRepo opens the platforms collection. sealer seals the inline cloud-init user data
// of Platform specs; a process that never writes or reads one may pass nil.
func NewMongoPlatformRepo(db *mongo.Database, sealer *secret.Sealer) (*MongoPlatformRepo, error) {
	col := db.Collection("platforms")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	_, err := col.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "siteId", Value: 1}, {Key: "name", Value: 1}},
		Options: options.Index().SetUnique(true).SetName("site_platform_name"),
	})
	if err != nil {
		return nil, err
	}

	return &MongoPlatformRepo{col: col, sealer: sealer}, nil
}

func (r *MongoPlatformRepo) Create(ctx context.Context, platform *platformdomain.Platform) error {
	doc := toDoc(platform)
	if err := r.seal(doc.Spec); err != nil {
		return err
	}
	if err := r.sealStatus(doc.Status); err != nil {
		return err
	}
	_, err := r.col.InsertOne(ctx, doc)
	if mongo.IsDuplicateKeyError(err) {
		return platformdomain.ErrPlatformNameTaken
	}
	return err
}

func (r *MongoPlatformRepo) FindByID(ctx context.Context, id string) (*platformdomain.Platform, error) {
	var doc platformDoc
	err := r.col.FindOne(ctx, bson.M{"_id": id}).Decode(&doc)
	if err == mongo.ErrNoDocuments {
		return nil, platformdomain.ErrPlatformNotFound
	}
	if err != nil {
		return nil, err
	}
	platform := toPlatform(&doc)
	if err := r.open(&doc, platform); err != nil {
		return nil, err
	}
	return platform, nil
}

func (r *MongoPlatformRepo) List(ctx context.Context, siteID string) ([]*platformdomain.Platform, error) {
	query := bson.M{}
	if siteID != "" {
		query["siteId"] = siteID
	}

	cursor, err := r.col.Find(ctx, query, options.Find().SetSort(bson.D{{Key: "name", Value: 1}}))
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)

	var docs []platformDoc
	if err := cursor.All(ctx, &docs); err != nil {
		return nil, err
	}

	platforms := make([]*platformdomain.Platform, len(docs))
	for i := range docs {
		platforms[i] = toPlatform(&docs[i])
		if err := r.open(&docs[i], platforms[i]); err != nil {
			return nil, err
		}
	}
	return platforms, nil
}

func (r *MongoPlatformRepo) Update(ctx context.Context, platform *platformdomain.Platform) error {
	result, err := r.col.UpdateOne(ctx,
		bson.M{"_id": platform.ID},
		bson.M{"$set": bson.M{
			"name":               platform.Name,
			"integrationId":      platform.IntegrationID,
			"ownedIntegrationId": platform.OwnedIntegrationID,
			"gpuStackOwner":      string(platform.GPUStackOwner),
			"monitoringLinks":    toMonitoringLinkDocs(platform.MonitoringLinks),
			"containerRuntime":   string(platform.ContainerRuntime),
			"gpuDriver":          toGPUDriverDoc(platform.GPUDriver),
			"gpuGresType":        platform.GPUGresType,
			"ociContainers":      platform.OCIContainers,
			"pmix":               platform.PMIx,
			"updatedAt":          platform.UpdatedAt,
		}},
	)
	if mongo.IsDuplicateKeyError(err) {
		return platformdomain.ErrPlatformNameTaken
	}
	if err != nil {
		return err
	}
	if result.MatchedCount == 0 {
		return platformdomain.ErrPlatformNotFound
	}
	return nil
}

func (r *MongoPlatformRepo) UpdateSyncState(
	ctx context.Context,
	id, integrationID string,
	state platformdomain.SyncState,
) error {
	result, err := r.col.UpdateOne(ctx,
		bson.M{"_id": id, "integrationId": integrationID},
		bson.M{"$set": bson.M{"sync": platformSync{
			LastStartedAt:   state.LastStartedAt,
			LastSucceededAt: state.LastSucceededAt,
			LastError:       state.LastError,
			MemberCount:     state.MemberCount,
			MatchedCount:    state.MatchedCount,
		}}},
	)
	if err != nil {
		return err
	}
	if result.MatchedCount == 0 {
		return platformdomain.ErrPlatformNotFound
	}
	return nil
}

// SetGPUOperator implements platformdomain.GPUOperatorRecorder. It writes the record (or unsets
// it for nil) and the gpuStackOwner policy in one document update so a reader never sees them
// disagree.
func (r *MongoPlatformRepo) SetGPUOperator(
	ctx context.Context,
	platformID string,
	operator *platformdomain.GPUOperator,
	owner platformdomain.GPUStackOwner,
) error {
	update := bson.M{"$set": bson.M{"gpuStackOwner": string(owner), "updatedAt": time.Now().UTC()}}
	if operator == nil {
		update["$unset"] = bson.M{"gpuOperator": ""}
	} else {
		update["$set"].(bson.M)["gpuOperator"] = toGPUOperatorDoc(*operator)
	}
	result, err := r.col.UpdateOne(ctx, bson.M{"_id": platformID}, update)
	if err != nil {
		return err
	}
	if result.MatchedCount == 0 {
		return platformdomain.ErrPlatformNotFound
	}
	return nil
}

// UpdateGPUOperatorState implements platformdomain.GPUOperatorRecorder. The filter on
// lastWorkflowId is the fence: a Task of a superseded Workflow matches nothing and changes
// nothing, which is reported as false rather than an error.
func (r *MongoPlatformRepo) UpdateGPUOperatorState(
	ctx context.Context,
	platformID, workflowID string,
	state platformdomain.GPUOperatorState,
	at time.Time,
) (bool, error) {
	if workflowID == "" {
		return false, nil
	}
	set := bson.M{"gpuOperator.state": string(state), "gpuOperator.updatedAt": at}
	if state == platformdomain.GPUOperatorAbsent {
		set["gpuStackOwner"] = string(platformdomain.GPUStackOwnerProvisioning)
	}
	result, err := r.col.UpdateOne(ctx,
		bson.M{"_id": platformID, "gpuOperator.lastWorkflowId": workflowID},
		bson.M{"$set": set},
	)
	if err != nil {
		return false, err
	}
	return result.MatchedCount > 0, nil
}

// RecordRemediationOutcome implements platformdomain.GPUOperatorRecorder, fenced on lastWorkflowId
// like UpdateGPUOperatorState.
func (r *MongoPlatformRepo) RecordRemediationOutcome(
	ctx context.Context,
	platformID, workflowID string,
	outcome platformdomain.AutoNodeRemediationOutcome,
) (bool, error) {
	if workflowID == "" {
		return false, nil
	}
	result, err := r.col.UpdateOne(ctx,
		bson.M{"_id": platformID, "gpuOperator.lastWorkflowId": workflowID},
		bson.M{"$set": bson.M{"gpuOperator.remediationOutcome": toRemediationOutcomeDoc(outcome)}},
	)
	if err != nil {
		return false, err
	}
	return result.MatchedCount > 0, nil
}

// SetOmnistat implements platformdomain.OmnistatRecorder: it writes the record, or unsets it for nil.
func (r *MongoPlatformRepo) SetOmnistat(ctx context.Context, platformID string, omnistat *platformdomain.Omnistat) error {
	update := bson.M{"$set": bson.M{"updatedAt": time.Now().UTC()}}
	if omnistat == nil {
		update["$unset"] = bson.M{"omnistat": ""}
	} else {
		update["$set"].(bson.M)["omnistat"] = toOmnistatDoc(omnistat)
	}
	result, err := r.col.UpdateOne(ctx, bson.M{"_id": platformID}, update)
	if err != nil {
		return err
	}
	if result.MatchedCount == 0 {
		return platformdomain.ErrPlatformNotFound
	}
	return nil
}

// UpdateOmnistatState implements platformdomain.OmnistatRecorder. The filter on lastWorkflowId is
// the fence: a Task of a superseded Workflow matches nothing and changes nothing, reported as false.
func (r *MongoPlatformRepo) UpdateOmnistatState(
	ctx context.Context,
	platformID, workflowID string,
	state platformdomain.OmnistatState,
	at time.Time,
) (bool, error) {
	if workflowID == "" {
		return false, nil
	}
	result, err := r.col.UpdateOne(ctx,
		bson.M{"_id": platformID, "omnistat.lastWorkflowId": workflowID},
		bson.M{"$set": bson.M{"omnistat.state": string(state), "omnistat.updatedAt": at}},
	)
	if err != nil {
		return false, err
	}
	return result.MatchedCount > 0, nil
}

// SetHardwareCounterNodes implements platformdomain.OmnistatRecorder under the same lastWorkflowId
// fence as UpdateOmnistatState. It sets only the nodes, so the requested flag the deployment wrote
// stays; on a record written before the counters existed it creates hardwareCounters with
// requested false.
func (r *MongoPlatformRepo) SetHardwareCounterNodes(
	ctx context.Context,
	platformID, workflowID string,
	nodes []platformdomain.HardwareCounterNode,
	at time.Time,
) (bool, error) {
	if workflowID == "" {
		return false, nil
	}
	result, err := r.col.UpdateOne(ctx,
		bson.M{"_id": platformID, "omnistat.lastWorkflowId": workflowID},
		bson.M{"$set": bson.M{"omnistat.hardwareCounters.nodes": toHardwareCounterNodeDocs(nodes), "omnistat.updatedAt": at}},
	)
	if err != nil {
		return false, err
	}
	return result.MatchedCount > 0, nil
}

func toHardwareCounterNodeDocs(nodes []platformdomain.HardwareCounterNode) []hardwareCounterNodeDoc {
	docs := make([]hardwareCounterNodeDoc, len(nodes))
	for i, node := range nodes {
		docs[i] = hardwareCounterNodeDoc{ServerID: node.ServerID, State: string(node.State), Reason: node.Reason}
	}
	return docs
}

// SetDeviceMetricsExporter implements platformdomain.DeviceMetricsExporterRecorder: it writes the
// record, or unsets it for nil.
func (r *MongoPlatformRepo) SetDeviceMetricsExporter(ctx context.Context, platformID string, exporter *platformdomain.DeviceMetricsExporter) error {
	update := bson.M{"$set": bson.M{"updatedAt": time.Now().UTC()}}
	if exporter == nil {
		update["$unset"] = bson.M{"deviceMetricsExporter": ""}
	} else {
		update["$set"].(bson.M)["deviceMetricsExporter"] = toDeviceMetricsExporterDoc(exporter)
	}
	result, err := r.col.UpdateOne(ctx, bson.M{"_id": platformID}, update)
	if err != nil {
		return err
	}
	if result.MatchedCount == 0 {
		return platformdomain.ErrPlatformNotFound
	}
	return nil
}

// UpdateDeviceMetricsExporterState implements platformdomain.DeviceMetricsExporterRecorder. The
// filter on lastWorkflowId is the fence: a Task of a superseded Workflow matches nothing and changes
// nothing, reported as false.
func (r *MongoPlatformRepo) UpdateDeviceMetricsExporterState(
	ctx context.Context,
	platformID, workflowID string,
	state platformdomain.DeviceMetricsExporterState,
	at time.Time,
) (bool, error) {
	return r.updateDeviceMetricsExporter(ctx, platformID, workflowID,
		bson.M{"deviceMetricsExporter.state": string(state), "deviceMetricsExporter.updatedAt": at})
}

// UpdateDeviceMetricsExporterGPUIdentity implements platformdomain.DeviceMetricsExporterRecorder,
// under the same fence as the state.
func (r *MongoPlatformRepo) UpdateDeviceMetricsExporterGPUIdentity(
	ctx context.Context,
	platformID, workflowID string,
	identity platformdomain.GPUIdentity,
	at time.Time,
) (bool, error) {
	return r.updateDeviceMetricsExporter(ctx, platformID, workflowID,
		bson.M{"deviceMetricsExporter.gpuIdentity": string(identity), "deviceMetricsExporter.updatedAt": at})
}

func (r *MongoPlatformRepo) updateDeviceMetricsExporter(ctx context.Context, platformID, workflowID string, set bson.M) (bool, error) {
	if workflowID == "" {
		return false, nil
	}
	result, err := r.col.UpdateOne(ctx,
		bson.M{"_id": platformID, "deviceMetricsExporter.lastWorkflowId": workflowID},
		bson.M{"$set": set},
	)
	if err != nil {
		return false, err
	}
	return result.MatchedCount > 0, nil
}

func toDeviceMetricsExporterDoc(exporter *platformdomain.DeviceMetricsExporter) *deviceMetricsExporterDoc {
	if exporter == nil {
		return nil
	}
	return &deviceMetricsExporterDoc{
		Enabled: exporter.Enabled, Version: exporter.Version, InstallMethod: string(exporter.InstallMethod),
		ObservabilityServerID: exporter.ObservabilityServerID, State: string(exporter.State),
		GPUIdentity: string(exporter.GPUIdentity), LastWorkflowID: exporter.LastWorkflowID,
		UpdatedAt: exporter.UpdatedAt,
	}
}

func toDeviceMetricsExporter(doc *deviceMetricsExporterDoc) *platformdomain.DeviceMetricsExporter {
	if doc == nil {
		return nil
	}
	return &platformdomain.DeviceMetricsExporter{
		Enabled: doc.Enabled, Version: doc.Version,
		InstallMethod:         platformdomain.ObservabilityInstallMethod(doc.InstallMethod),
		ObservabilityServerID: doc.ObservabilityServerID,
		State:                 platformdomain.DeviceMetricsExporterState(doc.State),
		GPUIdentity:           platformdomain.GPUIdentity(doc.GPUIdentity),
		LastWorkflowID:        doc.LastWorkflowID, UpdatedAt: doc.UpdatedAt,
	}
}

func toOmnistatDoc(omnistat *platformdomain.Omnistat) *omnistatDoc {
	if omnistat == nil {
		return nil
	}
	return &omnistatDoc{
		Enabled: omnistat.Enabled, Version: omnistat.Version, InstallMethod: string(omnistat.InstallMethod),
		ObservabilityServerID: omnistat.ObservabilityServerID, State: string(omnistat.State),
		HardwareCounters: &hardwareCountersDoc{
			Requested: omnistat.HardwareCounters.Requested, Nodes: toHardwareCounterNodeDocs(omnistat.HardwareCounters.Nodes),
		},
		LastWorkflowID: omnistat.LastWorkflowID, UpdatedAt: omnistat.UpdatedAt,
	}
}

func toOmnistat(doc *omnistatDoc) *platformdomain.Omnistat {
	if doc == nil {
		return nil
	}
	method := platformdomain.ObservabilityInstallMethod(doc.InstallMethod)
	if method == "" {
		method = platformdomain.ObservabilityInstallContainer
	}
	var counters platformdomain.HardwareCounters
	if doc.HardwareCounters != nil {
		counters.Requested = doc.HardwareCounters.Requested
		for _, node := range doc.HardwareCounters.Nodes {
			counters.Nodes = append(counters.Nodes, platformdomain.HardwareCounterNode{
				ServerID: node.ServerID, State: platformdomain.HardwareCounterState(node.State), Reason: node.Reason,
			})
		}
	}
	return &platformdomain.Omnistat{
		Enabled: doc.Enabled, Version: doc.Version, InstallMethod: method,
		ObservabilityServerID: doc.ObservabilityServerID,
		State:                 platformdomain.OmnistatState(doc.State), HardwareCounters: counters,
		LastWorkflowID: doc.LastWorkflowID, UpdatedAt: doc.UpdatedAt,
	}
}

func toGPUOperatorDoc(operator platformdomain.GPUOperator) *gpuOperatorDoc {
	settings := operator.Settings
	return &gpuOperatorDoc{
		Enabled: settings.Enabled, Version: settings.Version,
		AllocationMode: string(settings.AllocationMode), DRADriverVersion: settings.DRADriverVersion,
		ResourceNaming: string(settings.ResourceNaming),
		NodeLabeller:   settings.NodeLabeller, MetricsExporter: settings.MetricsExporter,
		State: string(operator.State), LastWorkflowID: operator.LastWorkflowID,
		UpdatedAt:          operator.UpdatedAt,
		RemediationOutcome: optionalRemediationOutcomeDoc(operator.RemediationOutcome),
	}
}

func optionalRemediationOutcomeDoc(outcome *platformdomain.AutoNodeRemediationOutcome) *remediationOutcomeDoc {
	if outcome == nil {
		return nil
	}
	doc := toRemediationOutcomeDoc(*outcome)
	return &doc
}

func toRemediationOutcomeDoc(outcome platformdomain.AutoNodeRemediationOutcome) remediationOutcomeDoc {
	servers := outcome.VirtualFunctionServerIDs
	if servers == nil {
		servers = []string{}
	}
	return remediationOutcomeDoc{Active: outcome.Active, VirtualFunctionServerIDs: servers, ReportedAt: outcome.ReportedAt}
}

func toRemediationOutcome(doc *remediationOutcomeDoc) *platformdomain.AutoNodeRemediationOutcome {
	if doc == nil {
		return nil
	}
	return &platformdomain.AutoNodeRemediationOutcome{
		Active: doc.Active, VirtualFunctionServerIDs: doc.VirtualFunctionServerIDs, ReportedAt: doc.ReportedAt,
	}
}

func optionalGPUOperatorDoc(operator *platformdomain.GPUOperator) *gpuOperatorDoc {
	if operator == nil {
		return nil
	}
	return toGPUOperatorDoc(*operator)
}

func toGPUOperator(doc *gpuOperatorDoc) *platformdomain.GPUOperator {
	if doc == nil {
		return nil
	}
	return &platformdomain.GPUOperator{
		Settings: platformdomain.GPUOperatorSettings{
			Enabled: doc.Enabled, Version: doc.Version,
			AllocationMode:   platformdomain.GPUAllocationMode(doc.AllocationMode),
			DRADriverVersion: doc.DRADriverVersion,
			ResourceNaming:   platformdomain.GPUResourceNaming(doc.ResourceNaming),
			NodeLabeller:     doc.NodeLabeller, MetricsExporter: doc.MetricsExporter,
		},
		State: platformdomain.GPUOperatorState(doc.State), LastWorkflowID: doc.LastWorkflowID,
		UpdatedAt:          doc.UpdatedAt,
		RemediationOutcome: toRemediationOutcome(doc.RemediationOutcome),
	}
}

func (r *MongoPlatformRepo) Delete(ctx context.Context, id string) error {
	result, err := r.col.DeleteOne(ctx, bson.M{"_id": id})
	if err != nil {
		return err
	}
	if result.DeletedCount == 0 {
		return platformdomain.ErrPlatformNotFound
	}
	return nil
}

func toDoc(platform *platformdomain.Platform) *platformDoc {
	return &platformDoc{
		ID:                    platform.ID,
		SiteID:                platform.SiteID,
		Name:                  platform.Name,
		Type:                  string(platform.Type),
		Spec:                  toSpecDoc(platform.Spec),
		Generation:            platform.Generation,
		Status:                toStatusDoc(platform.Status),
		IntegrationID:         platform.IntegrationID,
		OwnedIntegrationID:    platform.OwnedIntegrationID,
		GPUStackOwner:         string(platform.GPUStackOwner),
		MonitoringLinks:       toMonitoringLinkDocs(platform.MonitoringLinks),
		GPUOperator:           optionalGPUOperatorDoc(platform.GPUOperator),
		Omnistat:              toOmnistatDoc(platform.Omnistat),
		DeviceMetricsExporter: toDeviceMetricsExporterDoc(platform.DeviceMetricsExporter),
		ContainerRuntime:      string(platform.ContainerRuntime),
		GPUDriver:             toGPUDriverDoc(platform.GPUDriver),
		GPUGresType:           platform.GPUGresType,
		OCIContainers:         platform.OCIContainers,
		PMIx:                  platform.PMIx,
		Sync: platformSync{
			LastStartedAt:   platform.Sync.LastStartedAt,
			LastSucceededAt: platform.Sync.LastSucceededAt,
			LastError:       platform.Sync.LastError,
			MemberCount:     platform.Sync.MemberCount,
			MatchedCount:    platform.Sync.MatchedCount,
		},
		CreatedAt: platform.CreatedAt,
		UpdatedAt: platform.UpdatedAt,
	}
}

func toPlatform(doc *platformDoc) *platformdomain.Platform {
	return &platformdomain.Platform{
		ID:                    doc.ID,
		SiteID:                doc.SiteID,
		Name:                  doc.Name,
		Type:                  platformdomain.PlatformType(doc.Type),
		Spec:                  doc.Spec.toDomain(),
		Generation:            doc.Generation,
		Status:                doc.Status.toDomain(),
		IntegrationID:         doc.IntegrationID,
		OwnedIntegrationID:    doc.OwnedIntegrationID,
		GPUStackOwner:         platformdomain.GPUStackOwner(doc.GPUStackOwner),
		MonitoringLinks:       toMonitoringLinks(doc.MonitoringLinks),
		GPUOperator:           toGPUOperator(doc.GPUOperator),
		Omnistat:              toOmnistat(doc.Omnistat),
		DeviceMetricsExporter: toDeviceMetricsExporter(doc.DeviceMetricsExporter),
		ContainerRuntime:      platformdomain.ContainerRuntime(doc.ContainerRuntime),
		GPUDriver:             toGPUDriver(doc.GPUDriver),
		GPUGresType:           doc.GPUGresType,
		OCIContainers:         doc.OCIContainers,
		PMIx:                  doc.PMIx,
		MemberTemplates:       toMemberTemplates(doc.MemberTemplates),
		Sync: platformdomain.SyncState{
			LastStartedAt:   doc.Sync.LastStartedAt,
			LastSucceededAt: doc.Sync.LastSucceededAt,
			LastError:       doc.Sync.LastError,
			MemberCount:     doc.Sync.MemberCount,
			MatchedCount:    doc.Sync.MatchedCount,
		},
		CreatedAt: doc.CreatedAt,
		UpdatedAt: doc.UpdatedAt,
	}
}

// toMonitoringLinkDocs always returns a non-nil slice so an Update that clears the links stores
// an empty array rather than null; the omitempty tag then keeps inserts free of an empty field.
func toMonitoringLinkDocs(links []platformdomain.MonitoringLink) []monitoringLinkDoc {
	docs := make([]monitoringLinkDoc, len(links))
	for i, link := range links {
		docs[i] = monitoringLinkDoc{Name: link.Name, URL: link.URL}
	}
	return docs
}

// toMonitoringLinks maps stored links, reading a missing field (pre-2026-10-12 documents) as [].
func toMonitoringLinks(docs []monitoringLinkDoc) []platformdomain.MonitoringLink {
	links := make([]platformdomain.MonitoringLink, len(docs))
	for i, doc := range docs {
		links[i] = platformdomain.MonitoringLink{Name: doc.Name, URL: doc.URL}
	}
	return links
}
