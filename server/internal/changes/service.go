package changes

import (
	"context"
	"net/http"
	"time"

	"github.com/Himanxu05/changeboard/server/internal/auth"
	"github.com/Himanxu05/changeboard/server/internal/httpx"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// CreateInput contains validated fields for creating a change request.
type CreateInput struct {
	Title        string
	Description  string
	System       string
	Risk         Risk
	RollbackPlan string
	WindowStart  time.Time
	WindowEnd    time.Time
}

// EditInput contains optional validated fields for patching a draft.
type EditInput struct {
	Title        *string
	Description  *string
	System       *string
	Risk         *Risk
	RollbackPlan *string
	WindowStart  *time.Time
	WindowEnd    *time.Time
}

// ListQuery filters and paginates change requests.
type ListQuery struct {
	Status *Status
	Risk   *Risk
	Mine   bool
	Limit  int64
	Cursor string
}

// Service implements change-request persistence with optimistic locking.
type Service struct {
	col *mongo.Collection
}

// NewService creates a Service backed by the changes collection.
func NewService(col *mongo.Collection) *Service {
	return &Service{col: col}
}

func toPerson(u auth.AuthUser) Person { return Person{ID: u.ID, Name: u.Name} }

func toState(d Doc) ChangeState {
	ids := make([]string, 0, len(d.Approvals))
	for _, a := range d.Approvals {
		ids = append(ids, a.By.ID)
	}
	return ChangeState{
		Status:      d.Status,
		OwnerID:     d.Owner.ID,
		Risk:        d.Risk,
		ApproverIDs: ids,
		WindowStart: d.WindowStart,
		WindowEnd:   d.WindowEnd,
	}
}

// ToView converts a Doc into a user-specific API View including allowedActions.
func ToView(d Doc, u auth.AuthUser, now time.Time) View {
	approvals := d.Approvals
	if approvals == nil {
		approvals = []Approval{}
	}
	return View{
		ID:                d.ID.Hex(),
		Title:             d.Title,
		Description:       d.Description,
		System:            d.System,
		Risk:              d.Risk,
		RollbackPlan:      d.RollbackPlan,
		WindowStart:       d.WindowStart,
		WindowEnd:         d.WindowEnd,
		Status:            d.Status,
		Owner:             d.Owner,
		Approvals:         approvals,
		History:           d.History,
		Version:           d.Version,
		CreatedAt:         d.CreatedAt,
		UpdatedAt:         d.UpdatedAt,
		RequiredApprovals: RequiredApprovals(d.Risk),
		AllowedActions:    AllowedActions(toState(d), Actor{ID: u.ID, Role: u.Role}, now),
	}
}

// Create inserts a new draft change request with an initial audit trail entry.
func (s *Service) Create(ctx context.Context, in CreateInput, u auth.AuthUser) (Doc, error) {
	now := time.Now().UTC()
	doc := Doc{
		ID:           bson.NewObjectID(),
		Title:        in.Title,
		Description:  in.Description,
		System:       in.System,
		Risk:         in.Risk,
		RollbackPlan: in.RollbackPlan,
		WindowStart:  in.WindowStart.UTC(),
		WindowEnd:    in.WindowEnd.UTC(),
		Status:       StatusDraft,
		Owner:        toPerson(u),
		Approvals:    []Approval{},
		History: []HistoryEntry{{
			Action: "create",
			To:     string(StatusDraft),
			By:     toPerson(u),
			At:     now,
		}},
		Version:   0,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if _, err := s.col.InsertOne(ctx, doc); err != nil {
		return Doc{}, err
	}
	return doc, nil
}

// Get fetches a change request by hex ObjectID.
func (s *Service) Get(ctx context.Context, id string) (Doc, error) {
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return Doc{}, httpx.Err(http.StatusBadRequest, "Invalid id")
	}
	var doc Doc
	err = s.col.FindOne(ctx, bson.D{{Key: "_id", Value: oid}}).Decode(&doc)
	if err == mongo.ErrNoDocuments {
		return Doc{}, httpx.NotFound("Change")
	}
	if err != nil {
		return Doc{}, err
	}
	return doc, nil
}

// Edit modifies a draft change request owned by u using optimistic locking.
func (s *Service) Edit(ctx context.Context, id string, in EditInput, u auth.AuthUser) (Doc, error) {
	cur, err := s.Get(ctx, id)
	if err != nil {
		return Doc{}, err
	}
	if cur.Owner.ID != u.ID {
		return Doc{}, httpx.Err(http.StatusForbidden, "Only the requester can edit this change")
	}
	if cur.Status != StatusDraft {
		return Doc{}, httpx.Err(http.StatusConflict, "Only drafts can be edited")
	}
	now := time.Now().UTC()
	setFields := bson.D{{Key: "updatedAt", Value: now}}
	if in.Title != nil {
		setFields = append(setFields, bson.E{Key: "title", Value: *in.Title})
	}
	if in.Description != nil {
		setFields = append(setFields, bson.E{Key: "description", Value: *in.Description})
	}
	if in.System != nil {
		setFields = append(setFields, bson.E{Key: "system", Value: *in.System})
	}
	if in.Risk != nil {
		setFields = append(setFields, bson.E{Key: "risk", Value: *in.Risk})
	}
	if in.RollbackPlan != nil {
		setFields = append(setFields, bson.E{Key: "rollbackPlan", Value: *in.RollbackPlan})
	}
	if in.WindowStart != nil {
		setFields = append(setFields, bson.E{Key: "windowStart", Value: in.WindowStart.UTC()})
	}
	if in.WindowEnd != nil {
		setFields = append(setFields, bson.E{Key: "windowEnd", Value: in.WindowEnd.UTC()})
	}
	update := bson.D{
		{Key: "$set", Value: setFields},
		{Key: "$push", Value: bson.D{{Key: "history", Value: HistoryEntry{
			Action: "edit",
			From:   string(StatusDraft),
			To:     string(StatusDraft),
			By:     toPerson(u),
			At:     now,
		}}}},
		{Key: "$inc", Value: bson.D{{Key: "version", Value: 1}}},
	}
	return s.conditionalUpdate(ctx, cur, update)
}

// ApplyAction evaluates the workflow state machine and commits the transition atomically.
func (s *Service) ApplyAction(ctx context.Context, id string, action Action, u auth.AuthUser, comment string) (Doc, error) {
	cur, err := s.Get(ctx, id)
	if err != nil {
		return Doc{}, err
	}
	now := time.Now().UTC()
	dec := Decide(toState(cur), Actor{ID: u.ID, Role: u.Role}, action, now, comment)
	if !dec.OK {
		return Doc{}, httpx.Err(dec.Code, dec.Reason)
	}
	entry := HistoryEntry{
		Action:  string(action),
		From:    string(cur.Status),
		To:      string(dec.Next),
		By:      toPerson(u),
		Comment: comment,
		At:      now,
	}
	setFields := bson.D{
		{Key: "status", Value: dec.Next},
		{Key: "updatedAt", Value: now},
	}
	pushFields := bson.D{{Key: "history", Value: entry}}
	if action == ActionApprove {
		pushFields = append(pushFields, bson.E{Key: "approvals", Value: Approval{By: toPerson(u), At: now}})
	}
	if action == ActionRevise {
		setFields = append(setFields, bson.E{Key: "approvals", Value: []Approval{}})
	}
	update := bson.D{
		{Key: "$set", Value: setFields},
		{Key: "$push", Value: pushFields},
		{Key: "$inc", Value: bson.D{{Key: "version", Value: 1}}},
	}
	return s.conditionalUpdate(ctx, cur, update)
}

func (s *Service) conditionalUpdate(ctx context.Context, cur Doc, update bson.D) (Doc, error) {
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	var updated Doc
	err := s.col.FindOneAndUpdate(
		ctx,
		bson.D{{Key: "_id", Value: cur.ID}, {Key: "version", Value: cur.Version}},
		update,
		opts,
	).Decode(&updated)
	if err == mongo.ErrNoDocuments {
		return Doc{}, httpx.Err(http.StatusConflict, "This change was modified by someone else. Reload and try again.")
	}
	if err != nil {
		return Doc{}, err
	}
	return updated, nil
}

// List performs keyset (cursor) pagination over change requests, newest first.
func (s *Service) List(ctx context.Context, q ListQuery, u auth.AuthUser) ([]View, *string, error) {
	filter := bson.D{}
	if q.Status != nil {
		filter = append(filter, bson.E{Key: "status", Value: *q.Status})
	}
	if q.Risk != nil {
		filter = append(filter, bson.E{Key: "risk", Value: *q.Risk})
	}
	if q.Mine {
		filter = append(filter, bson.E{Key: "owner.id", Value: u.ID})
	}
	if q.Cursor != "" {
		oid, err := bson.ObjectIDFromHex(q.Cursor)
		if err != nil {
			return nil, nil, httpx.Err(http.StatusBadRequest, "Invalid cursor")
		}
		filter = append(filter, bson.E{Key: "_id", Value: bson.D{{Key: "$lt", Value: oid}}})
	}

	opts := options.Find().
		SetSort(bson.D{{Key: "_id", Value: -1}}).
		SetLimit(q.Limit + 1).
		SetProjection(bson.D{{Key: "history", Value: 0}})
	cur, err := s.col.Find(ctx, filter, opts)
	if err != nil {
		return nil, nil, err
	}
	defer cur.Close(ctx)

	var rows []Doc
	if err := cur.All(ctx, &rows); err != nil {
		return nil, nil, err
	}
	hasMore := int64(len(rows)) > q.Limit
	if hasMore {
		rows = rows[:q.Limit]
	}
	now := time.Now().UTC()
	items := make([]View, 0, len(rows))
	for _, d := range rows {
		items = append(items, ToView(d, u, now))
	}
	var nextCursor *string
	if hasMore && len(rows) > 0 {
		hex := rows[len(rows)-1].ID.Hex()
		nextCursor = &hex
	}
	return items, nextCursor, nil
}
