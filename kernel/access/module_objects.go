package access

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"strconv"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
)

// StationObjectAppended is the answer to a part of a growing object.
type StationObjectAppended struct {
	Received int64 `json:"received"`
}

// StationObjectStart starts the upload of a whole object.
type StationObjectStart struct {
	Fence int64 `json:"fence"`
	Size  int64 `json:"size"`
}

// StationObjectSession says how an upload is sent.
type StationObjectSession struct {
	PartSize int64 `json:"part_size"`
	Parts    int   `json:"parts"`
}

// StationObjectPart is a part that is kept.
type StationObjectPart struct {
	Size int64 `json:"size"`
}

// StationObjectCommit ends an object.
type StationObjectCommit struct {
	Fence  int64  `json:"fence"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256,omitempty"`
}

// StationObjectCommitted is a committed object.
type StationObjectCommitted struct {
	Size int64 `json:"size"`
}

// registerObjects binds the operations a Station writes the objects of an item it holds with.
func (s *Service) registerObjects(r *api.Registry) error {
	return errors.Join(
		api.HandlePartBytes(r, "appendStationObject", s.appendObjectCall),
		api.HandlePart(r, "startStationObject", s.startObjectCall),
		api.HandlePartBytes(r, "uploadStationObjectPart", s.uploadObjectPartCall),
		api.HandlePart(r, "commitStationObject", s.commitObjectCall),
	)
}

// objectsFor is the objects of Stations, or the error of a server made without them.
func (s *Service) objectsFor() (*stations.Objects, error) {
	if s.objects == nil {
		return nil, ErrConfig
	}
	return s.objects, nil
}

// planObject is the first step of every write, in the unit of the request: the Station's own row is held, it is noted as seen, and
// the item is checked to be held under the fence and the kind to declare the object. Nothing here moves a byte.
func (s *Service) planObject(ctx context.Context, call *api.PartCall, fence int64) (stations.Plan, *stations.Objects, error) {
	objects, err := s.objectsFor()
	if err != nil {
		return stations.Plan{}, nil, err
	}
	queue, err := s.queueFor()
	if err != nil {
		return stations.Plan{}, nil, err
	}
	item, err := itemOf(call.Call)
	if err != nil {
		return stations.Plan{}, nil, err
	}
	if err = s.holdStation(ctx, call.Tx, call.Scope, call.Principal); err != nil {
		return stations.Plan{}, nil, err
	}
	if err = queue.Seen(ctx, call.Tx, call.Scope, call.Principal.ID); err != nil {
		return stations.Plan{}, nil, err
	}
	plan, err := objects.Plan(ctx, call.Tx, call.Scope, call.Principal.ID, item, fence, call.Path("name"))
	return plan, objects, err
}

// objectAnswer turns the refusals of an object write into the API's. An object the kind does not declare is not found, as an item of
// another Organization is; a part not where the object ends says where it ends, so the Station sends again from there. What a Station tells its
// operator and the Flight apart (no room, too large, too many parts, bytes that were damaged) has a code of its own.
func objectAnswer(err error) error {
	var at *blob.OffsetError
	switch {
	case errors.As(err, &at):
		return api.NewError("conflict", "The part does not start where the object ends: the object holds "+strconv.FormatInt(at.Received, 10)+" bytes.")
	case errors.Is(err, stations.ErrRaced):
		return api.NewError("unavailable", "Another part of the object was being made. Send the part again.").WithRetryAfter(1)
	case errors.Is(err, stations.ErrNotAnObject), errors.Is(err, blob.ErrNotFound):
		return api.NewError("not_found", "There is no such object.")
	case errors.Is(err, blob.ErrFenced), errors.Is(err, blob.ErrNotGrowing), errors.Is(err, blob.ErrSessionClosed), errors.Is(err, stations.ErrObjectKind):
		return api.NewError("conflict", "The object cannot take this write now.")
	case errors.Is(err, blob.ErrQuotaExceeded):
		return api.NewError("storage_full", "The storage of the Organization is used up.")
	case errors.Is(err, stations.ErrTooBig), errors.Is(err, blob.ErrTooLarge):
		return api.NewError("object_too_large", "The object would be larger than the Organization allows.")
	case errors.Is(err, blob.ErrTooManyParts):
		return api.NewError("object_too_many_parts", "The object has as many parts as an object may have.")
	case errors.Is(err, blob.ErrIntegrity):
		return api.NewError("digest_mismatch", "The bytes do not match their SHA-256.")
	case errors.Is(err, stations.ErrNoObject), errors.Is(err, blob.ErrInvalid), errors.Is(err, blob.ErrIncomplete):
		return api.NewError("unprocessable", "The write cannot be applied: "+objectReason(err))
	}
	return stationAnswer(err)
}

func objectReason(err error) string {
	switch {
	case errors.Is(err, stations.ErrNoObject):
		return "no part was sent for the object under this fence."
	case errors.Is(err, blob.ErrIncomplete):
		return "the upload is not complete."
	}
	return "the request is not valid."
}

func fenceOf(call *api.PartCall) (int64, error) {
	n, ok := call.QueryInt("fence")
	if !ok || n < 1 {
		return 0, api.NewError("conflict", "The Station does not hold this item under that fence.")
	}
	return int64(n), nil
}

func (s *Service) appendObjectCall(ctx context.Context, call *api.PartCall, in api.Bytes) (StationObjectAppended, error) {
	fence, err := fenceOf(call)
	if err != nil {
		return StationObjectAppended{}, err
	}
	offset, ok := call.QueryInt("offset")
	if !ok || offset < 0 {
		return StationObjectAppended{}, api.NewError("unprocessable", "The offset is the number of bytes the object holds.")
	}
	plan, objects, err := s.planObject(ctx, call, fence)
	if err != nil {
		return StationObjectAppended{}, objectAnswer(err)
	}
	api.Later(call.Call, func(ctx context.Context) (any, error) {
		got, aerr := objects.Append(ctx, plan, int64(offset), bytes.NewReader(in.Data), int64(len(in.Data)), in.SHA256)
		if aerr != nil {
			return nil, objectAnswer(aerr)
		}
		return StationObjectAppended{Received: got.Received}, nil
	})
	return StationObjectAppended{}, nil
}

func (s *Service) startObjectCall(ctx context.Context, call *api.PartCall, in StationObjectStart) (StationObjectSession, error) {
	plan, objects, err := s.planObject(ctx, call, in.Fence)
	if err != nil {
		return StationObjectSession{}, objectAnswer(err)
	}
	api.Later(call.Call, func(ctx context.Context) (any, error) {
		sess, serr := objects.Start(ctx, plan, in.Size)
		if serr != nil {
			return nil, objectAnswer(serr)
		}
		return StationObjectSession{PartSize: sess.PartSize, Parts: sess.Parts}, nil
	})
	return StationObjectSession{}, nil
}

func (s *Service) uploadObjectPartCall(ctx context.Context, call *api.PartCall, in api.Bytes) (StationObjectPart, error) {
	fence, err := fenceOf(call)
	if err != nil {
		return StationObjectPart{}, err
	}
	n, err := strconv.Atoi(call.Path("part"))
	if err != nil || n < 1 {
		return StationObjectPart{}, api.NewError("not_found", "There is no such object.")
	}
	plan, objects, err := s.planObject(ctx, call, fence)
	if err != nil {
		return StationObjectPart{}, objectAnswer(err)
	}
	api.Later(call.Call, func(ctx context.Context) (any, error) {
		info, uerr := objects.UploadPart(ctx, plan, n, bytes.NewReader(in.Data), int64(len(in.Data)), in.SHA256)
		if uerr != nil {
			return nil, objectAnswer(uerr)
		}
		return StationObjectPart{Size: info.Size}, nil
	})
	return StationObjectPart{}, nil
}

func (s *Service) commitObjectCall(ctx context.Context, call *api.PartCall, in StationObjectCommit) (StationObjectCommitted, error) {
	var digest []byte
	if in.SHA256 != "" {
		var derr error
		if digest, derr = hex.DecodeString(in.SHA256); derr != nil {
			return StationObjectCommitted{}, api.NewError("unprocessable", "The SHA-256 is lower-case hexadecimal.")
		}
	}
	plan, objects, err := s.planObject(ctx, call, in.Fence)
	if err != nil {
		return StationObjectCommitted{}, objectAnswer(err)
	}
	api.Later(call.Call, func(ctx context.Context) (any, error) {
		if plan.Write.Growing {
			g, cerr := objects.CommitGrowing(ctx, plan, in.Size, digest)
			if cerr != nil {
				return nil, objectAnswer(cerr)
			}
			return StationObjectCommitted{Size: g.Size}, nil
		}
		o, cerr := objects.CommitWhole(ctx, plan)
		if cerr != nil {
			return nil, objectAnswer(cerr)
		}
		return StationObjectCommitted{Size: o.PlainSize}, nil
	})
	return StationObjectCommitted{}, nil
}
