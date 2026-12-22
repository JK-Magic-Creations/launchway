import type { Schemas } from "../../api/contract.gen.ts";
import type { Choice } from "../../kit/SelectField.tsx";

/** A role a member can have. */
export type Role = Schemas["MemberInfo"]["role"];

/** The roles a member can have, in the words the pages use. */
export const roleWords: Readonly<Record<Role, string>> = {
  owner: "Owner",
  maintainer: "Maintainer",
  developer: "Developer",
  viewer: "Viewer",
};

/** The roles as the choices of a select. */
export const roles: readonly Choice<Role>[] = [
  { value: "owner", label: roleWords.owner },
  { value: "maintainer", label: roleWords.maintainer },
  { value: "developer", label: roleWords.developer },
  { value: "viewer", label: roleWords.viewer },
];

/** The longest name of a member the server takes. */
export const longestMemberName = 80;

/** invitee is what the pages call who an invitation is for: the answer to a retry leaves the name out. */
export function invitee(invitation: Schemas["MemberInvitation"]): string {
  return invitation.name ?? "them";
}

/** called is what the pages call a member: their name, or their id when they have none. */
export function called(member: Schemas["MemberInfo"]): string {
  return member.name ?? member.id;
}
