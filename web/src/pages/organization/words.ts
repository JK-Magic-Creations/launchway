import type { Schemas } from "../../api/contract.gen.ts";

/** The roles a member can have, in the words the pages use. */
export const roleWords: Readonly<Record<Schemas["MemberInfo"]["role"], string>> = { owner: "Owner", viewer: "Viewer" };
