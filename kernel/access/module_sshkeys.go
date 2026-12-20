package access

import (
	"context"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
)

func sshKeyJSON(k SSHKeyInfo) SSHKeyJSON {
	out := SSHKeyJSON{ID: k.ID, Name: k.Name, Type: k.Type, Fingerprint: k.Fingerprint, CreatedAt: k.CreatedAt.UTC()}
	if k.LastUsedAt != nil {
		t := k.LastUsedAt.UTC()
		out.LastUsedAt = &t
	}
	return out
}

func (s *Service) listMemberSSHKeys(ctx context.Context, call *api.Call, _ api.None) (SSHKeyList, error) {
	m, err := s.caller(ctx, call)
	if err != nil {
		return SSHKeyList{}, err
	}
	rows, err := s.MemberSSHKeys(ctx, m)
	out := SSHKeyList{Keys: make([]SSHKeyJSON, 0, len(rows))}
	for _, r := range rows {
		out.Keys = append(out.Keys, sshKeyJSON(r))
	}
	return out, answer(err)
}

func (s *Service) addMemberSSHKey(ctx context.Context, call *api.Call, in SSHKeyAdd) (SSHKeyJSON, error) {
	m, err := s.caller(ctx, call)
	if err != nil {
		return SSHKeyJSON{}, err
	}
	k, err := s.AddMemberSSHKey(ctx, m, in.Name, in.PublicKey)
	if err != nil {
		return SSHKeyJSON{}, answer(gone(err))
	}
	call.SetStatus(201)
	return sshKeyJSON(k), nil
}

func (s *Service) removeMemberSSHKey(ctx context.Context, call *api.Call, _ api.None) (api.None, error) {
	return s.removeOwned(ctx, call, "key", s.RemoveMemberSSHKey)
}
