package server

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	serverdomain "github.com/maple52046/swallow/internal/core/server/domain"
)

const bootISOMountCollection = "boot_iso_mounts"

// bootISOMountDoc stores serverdomain.BootISOMount. It has no field for the BMC account, by design:
// the account must never reach the store. ServerID is absent, not empty, until the Server is
// recognized, so the conditional writes can test for its existence.
type bootISOMountDoc struct {
	ID             string     `bson:"_id"`
	ISOID          string     `bson:"isoId"`
	IntegrationID  string     `bson:"integrationId"`
	BMCAddress     string     `bson:"bmcAddress"`
	Status         string     `bson:"status"`
	Phase          string     `bson:"phase"`
	PhaseStartedAt time.Time  `bson:"phaseStartedAt"`
	PhaseEndsAt    *time.Time `bson:"phaseEndsAt,omitempty"`
	FailureCode    string     `bson:"failureCode,omitempty"`
	FailureMessage string     `bson:"failureMessage,omitempty"`
	StartedAt      time.Time  `bson:"startedAt"`
	AppliedAt      *time.Time `bson:"appliedAt,omitempty"`
	FinishedAt     *time.Time `bson:"finishedAt,omitempty"`
	RequestedBy    string     `bson:"requestedBy,omitempty"`
	HostUUID       string     `bson:"hostUuid,omitempty"`
	BootOverride   string     `bson:"bootOverride,omitempty"`
	ServerID       string     `bson:"serverId,omitempty"`
	// ExpiresAt drives the TTL index.
	ExpiresAt time.Time `bson:"expiresAt"`
}

func newBootISOMountDoc(m *serverdomain.BootISOMount) bootISOMountDoc {
	doc := bootISOMountDoc{
		ID: m.ID, ISOID: m.ISOID, IntegrationID: m.IntegrationID, BMCAddress: m.BMCAddress,
		Status: string(m.Status), Phase: string(m.Phase), PhaseStartedAt: m.PhaseStartedAt, PhaseEndsAt: m.PhaseEndsAt,
		StartedAt: m.StartedAt, AppliedAt: m.AppliedAt, FinishedAt: m.FinishedAt, RequestedBy: m.RequestedBy,
		HostUUID: m.HostUUID, BootOverride: m.BootOverride, ServerID: m.ServerID,
		ExpiresAt: m.StartedAt.Add(serverdomain.BootISOMountRetention),
	}
	if m.Failure != nil {
		doc.FailureCode, doc.FailureMessage = string(m.Failure.Code), m.Failure.Message
	}
	return doc
}

func toBootISOMount(doc *bootISOMountDoc) *serverdomain.BootISOMount {
	m := &serverdomain.BootISOMount{
		ID: doc.ID, ISOID: doc.ISOID, IntegrationID: doc.IntegrationID, BMCAddress: doc.BMCAddress,
		Status: serverdomain.BootISOMountStatus(doc.Status), Phase: serverdomain.BootMediaPhase(doc.Phase),
		PhaseStartedAt: doc.PhaseStartedAt, PhaseEndsAt: doc.PhaseEndsAt,
		StartedAt: doc.StartedAt, AppliedAt: doc.AppliedAt, FinishedAt: doc.FinishedAt, RequestedBy: doc.RequestedBy,
		HostUUID: doc.HostUUID, BootOverride: doc.BootOverride, ServerID: doc.ServerID,
	}
	if doc.FailureCode != "" {
		m.Failure = &serverdomain.BootISOMountFailure{Code: serverdomain.BootISOMountFailureCode(doc.FailureCode), Message: doc.FailureMessage}
	}
	return m
}

// MongoBootISOMountRepo stores Boot ISO mounts in the boot_iso_mounts collection. The API process
// writes their progress and the worker the Server they became; the two never write the same field.
type MongoBootISOMountRepo struct {
	col *mongo.Collection
}

var _ serverdomain.BootISOMountStore = (*MongoBootISOMountRepo)(nil)

// NewMongoBootISOMountRepo ensures the indexes and returns the repository. The unique index covers
// only running mounts, so it is what keeps one BMC from two mounts at once, whichever API processes
// accept them. MongoDB's TTL monitor runs about once a minute, so queries still bound the age
// themselves. Index creation is idempotent and has its own bounded context.
func NewMongoBootISOMountRepo(db *mongo.Database) (*MongoBootISOMountRepo, error) {
	col := db.Collection(bootISOMountCollection)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := col.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			Keys: bson.D{{Key: "bmcAddress", Value: 1}},
			Options: options.Index().SetName("boot_iso_mount_running_bmc").SetUnique(true).
				SetPartialFilterExpression(bson.M{"status": string(serverdomain.BootISOMountRunning)}),
		},
		{Keys: bson.D{{Key: "isoId", Value: 1}, {Key: "startedAt", Value: -1}}, Options: options.Index().SetName("boot_iso_mount_iso")},
		{Keys: bson.D{{Key: "expiresAt", Value: 1}}, Options: options.Index().SetName("boot_iso_mount_expiry").SetExpireAfterSeconds(0)},
	})
	if err != nil {
		return nil, err
	}
	return &MongoBootISOMountRepo{col: col}, nil
}

// Create implements serverdomain.BootISOMountStore.
func (r *MongoBootISOMountRepo) Create(ctx context.Context, mount *serverdomain.BootISOMount) error {
	_, err := r.col.InsertOne(ctx, newBootISOMountDoc(mount))
	if mongo.IsDuplicateKeyError(err) {
		return serverdomain.ErrBootISOMountRunning
	}
	return err
}

// Update implements serverdomain.BootISOMountStore: it matches only a running mount and sets only
// what a run changes, so it can neither revive a finished one nor drop a recorded Server.
func (r *MongoBootISOMountRepo) Update(ctx context.Context, mount *serverdomain.BootISOMount) error {
	doc := newBootISOMountDoc(mount)
	set := bson.M{"status": doc.Status, "phase": doc.Phase, "phaseStartedAt": doc.PhaseStartedAt}
	unset := bson.M{}
	put := func(field string, value any, present bool) {
		if present {
			set[field] = value
		} else {
			unset[field] = ""
		}
	}
	put("phaseEndsAt", doc.PhaseEndsAt, doc.PhaseEndsAt != nil)
	put("failureCode", doc.FailureCode, doc.FailureCode != "")
	put("failureMessage", doc.FailureMessage, doc.FailureMessage != "")
	put("appliedAt", doc.AppliedAt, doc.AppliedAt != nil)
	put("finishedAt", doc.FinishedAt, doc.FinishedAt != nil)
	put("hostUuid", doc.HostUUID, doc.HostUUID != "")
	put("bootOverride", doc.BootOverride, doc.BootOverride != "")
	update := bson.M{"$set": set}
	if len(unset) > 0 {
		update["$unset"] = unset
	}
	_, err := r.col.UpdateOne(ctx, bson.M{"_id": mount.ID, "status": string(serverdomain.BootISOMountRunning)}, update)
	return err
}

// InterruptStale implements serverdomain.BootISOMountStore.
func (r *MongoBootISOMountRepo) InterruptStale(ctx context.Context, startedBefore time.Time) error {
	failure := serverdomain.InterruptedBootISOMount()
	_, err := r.col.UpdateMany(ctx,
		bson.M{"status": string(serverdomain.BootISOMountRunning), "startedAt": bson.M{"$lte": startedBefore}},
		bson.M{
			"$set": bson.M{
				"status": string(serverdomain.BootISOMountFailed), "failureCode": string(failure.Code),
				"failureMessage": failure.Message, "finishedAt": time.Now().UTC(),
			},
			"$unset": bson.M{"phaseEndsAt": ""},
		})
	return err
}

// CountRunning implements serverdomain.BootISOMountStore.
func (r *MongoBootISOMountRepo) CountRunning(ctx context.Context) (int, error) {
	count, err := r.col.CountDocuments(ctx, bson.M{"status": string(serverdomain.BootISOMountRunning)})
	return int(count), err
}

// ListByISO implements serverdomain.BootISOMountStore.
func (r *MongoBootISOMountRepo) ListByISO(ctx context.Context, isoID string, since time.Time) ([]*serverdomain.BootISOMount, error) {
	return r.find(ctx, bson.M{"isoId": isoID, "startedAt": bson.M{"$gte": since}}, bson.D{{Key: "startedAt", Value: -1}, {Key: "_id", Value: 1}})
}

// ListUnrecognized implements serverdomain.BootISOMountStore.
func (r *MongoBootISOMountRepo) ListUnrecognized(ctx context.Context, integrationID string, since time.Time) ([]*serverdomain.BootISOMount, error) {
	query := bson.M{"appliedAt": bson.M{"$gte": since}, "serverId": bson.M{"$exists": false}}
	if integrationID != "" {
		query["integrationId"] = integrationID
	}
	return r.find(ctx, query, bson.D{{Key: "appliedAt", Value: -1}, {Key: "_id", Value: 1}})
}

func (r *MongoBootISOMountRepo) find(ctx context.Context, query bson.M, sort bson.D) ([]*serverdomain.BootISOMount, error) {
	cursor, err := r.col.Find(ctx, query, options.Find().SetSort(sort))
	if err != nil {
		return nil, err
	}
	var docs []bootISOMountDoc
	if err := cursor.All(ctx, &docs); err != nil {
		return nil, err
	}
	mounts := make([]*serverdomain.BootISOMount, 0, len(docs))
	for i := range docs {
		mounts = append(mounts, toBootISOMount(&docs[i]))
	}
	return mounts, nil
}

// SetServer implements serverdomain.BootISOMountStore. It joins the caller's transaction.
func (r *MongoBootISOMountRepo) SetServer(ctx context.Context, ids []string, serverID string) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := r.col.UpdateMany(ctx,
		bson.M{"_id": bson.M{"$in": ids}, "serverId": bson.M{"$exists": false}},
		bson.M{"$set": bson.M{"serverId": serverID}})
	return err
}

// CountHolding implements serverdomain.BootISOMountStore.
func (r *MongoBootISOMountRepo) CountHolding(ctx context.Context, isoID string, runningSince, appliedSince time.Time) (int, error) {
	count, err := r.col.CountDocuments(ctx, bson.M{"isoId": isoID, "$or": bson.A{
		bson.M{"status": string(serverdomain.BootISOMountRunning), "startedAt": bson.M{"$gte": runningSince}},
		bson.M{"appliedAt": bson.M{"$gte": appliedSince}, "serverId": bson.M{"$exists": false}},
	}})
	return int(count), err
}
