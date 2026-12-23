package blob

import "errors"

// The errors of the package. Compare them with errors.Is: the text is not a contract.
var (
	// ErrUnknownKind: the kind is not in the declarations; nothing is stored, listed or planned for it.
	ErrUnknownKind = errors.New("blob: the kind is not declared")
	// ErrNotFound: there is no such object, session or part in the Organization. An id of another Organization is the same
	// answer, so an id says nothing about what exists elsewhere.
	ErrNotFound = errors.New("blob: not found")
	// ErrCaller says a form of an upload that runs after its unit was given the context of another caller than the unit's, or of none: an
	// upload moves only in the name, and through the request, of the caller of the unit that decided it. It is also an ErrInvalid.
	ErrCaller = errors.New("blob: an upload moves only in the name of the caller of the unit that decided it")
	// ErrInvalid: an argument is not allowed (a size, a part number, a checksum, a name).
	ErrInvalid = errors.New("blob: invalid argument")
	// ErrTooManyParts: a growing object has as many parts as it may have (GrowConfig.MaxSegments). It is also an ErrInvalid.
	ErrTooManyParts = errors.New("blob: the object has the most parts it may have")
	// ErrQuotaExceeded: the Organization's limit (bytes or objects) leaves no room for the request. It is a hard cap, and not
	// the same as ErrBusy.
	ErrQuotaExceeded = errors.New("blob: the quota of the Organization is used up")
	// ErrBusy: the request could not be taken now (every quota slice was held by another request, every buffer for a part is
	// in use, a store is slow); try again.
	ErrBusy = errors.New("blob: busy, try again")
	// ErrNoPlacement: the kind has no placement for the Organization, and a placement is required.
	ErrNoPlacement = errors.New("blob: the kind has no placement")
	// ErrForbiddenStore: the store is not one the Organization's placement policy allows (or is in a region it does not).
	ErrForbiddenStore = errors.New("blob: the store is not allowed by the placement policy")
	// ErrPlacementInUse: a placement cannot stop naming a store that holds live objects of the kind.
	ErrPlacementInUse = errors.New("blob: the store still holds objects of the kind")
	// ErrNotImplemented: moving content between stores is a background migration that is not built; the model refuses it.
	ErrNotImplemented = errors.New("blob: moving a placement is not built")
	// ErrNoKeys: the kind must be encrypted, or a digest of the content kept sealed, and no key service is configured.
	ErrNoKeys = errors.New("blob: no key service is configured")
	// ErrSealMode: the placement does not allow the way the upload is sealed (by the uploader or by the control plane).
	ErrSealMode = errors.New("blob: the placement does not allow this way of sealing")
	// ErrSessionClosed: the session is not open (it was committed, abandoned or its time is up).
	ErrSessionClosed = errors.New("blob: the upload session is not open")
	// ErrIncomplete: parts are missing, or one is not as declared.
	ErrIncomplete = errors.New("blob: the upload is not complete")
	// ErrIntegrity: bytes are not what was declared, or what was stored (a digest, a size, a tag of a chunk).
	ErrIntegrity = errors.New("blob: the bytes do not match their digest")
	// ErrHeld: a legal hold is on the object.
	ErrHeld = errors.New("blob: the object is on legal hold")
	// ErrQuarantined: the bytes of the object are not the content that was declared for it; it is set apart and nothing deletes it.
	ErrQuarantined = errors.New("blob: the object is quarantined")
	// ErrSuspended: the Organization is suspended (a platform hold is active): it can be read and nothing can be written.
	ErrSuspended = errors.New("blob: the Organization is suspended and read-only")
	// ErrNotPlatform: a call that only the platform may make was not made through the admin door.
	ErrNotPlatform = errors.New("blob: only the platform may do this")
	// ErrRetained: the object's retention has not ended.
	ErrRetained = errors.New("blob: the object is retained")
	// ErrNeedsDirect: the bytes of this store are moved only by signed URL.
	ErrNeedsDirect = errors.New("blob: the store moves bytes by signed URL only")
	// ErrOrganizationHeld: an active legal hold is on an object of the Organization, so its bytes are not erased and its deletion
	// is refused; release the holds first. Holds are never deleted by the deletion of an Organization.
	ErrOrganizationHeld = errors.New("blob: an object of the Organization is on legal hold")
	// ErrReferenced: the object still has references (records that hold it); let go of them first.
	ErrReferenced = errors.New("blob: the object is still referenced")
	// ErrIsSource: live cache objects are made from this object, so it cannot be deleted before them.
	ErrIsSource = errors.New("blob: cache objects are made from this object")
	// ErrNoAudit: the audit recorder refused the record; the change was not made.
	ErrNoAudit = errors.New("blob: the audit record could not be written")
)
