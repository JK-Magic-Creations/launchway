// Where the links of a repository's document go. A document is written by someone else: only a web or mail address and a place in
// this repository become a link, and nothing it names is ever loaded.

import { viewAddress } from "./addresses.ts";

type Target =
  | { readonly kind: "outside"; readonly href: string }
  | { readonly kind: "inside"; readonly href: string }
  | { readonly kind: "heading"; readonly href: string };

/** Where a document is: its repository, the ref it was read at, its folder ("" at the top) and the names of the folders beside it. */
export type Place = {
  readonly repository: string;
  readonly ref?: string;
  readonly folder: string;
  readonly folders: ReadonlySet<string>;
};

/** slug is the name a heading is reached by. */
export function slug(text: string): string {
  return text
    .toLowerCase()
    .replace(/[^\p{Letter}\p{Number}\s_-]/gu, "")
    .trim()
    .replace(/\s+/g, "-");
}

function decoded(text: string): string | null {
  try {
    return decodeURIComponent(text);
  } catch {
    return null;
  }
}

/** pathIn is the path from the top of the repository that a relative address names from a folder, or null when it leaves the top. */
function pathIn(folder: string, address: string): string | null {
  const parts = address.startsWith("/") || folder === "" ? [] : folder.split("/");
  for (const part of address.split("/")) {
    if (part === "..") {
      if (parts.pop() === undefined) {
        return null;
      }
    } else if (part !== "" && part !== ".") {
      parts.push(part);
    }
  }
  return parts.join("/");
}

function inside(address: string, place: Place): Target | null {
  const text = decoded(address.split(/[?#]/)[0] ?? "");
  const path = text === null || text === "" ? null : pathIn(place.folder, text);
  if (path === null) {
    return null;
  }
  const folder = path === "" || address.endsWith("/") || place.folders.has(path);
  const view = {
    ...(place.ref === undefined ? {} : { ref: place.ref }),
    ...(folder ? { path } : { file: path }),
  };
  return { kind: "inside", href: viewAddress(place.repository, view) };
}

/** targetOf says where an address written in a document goes, or null when it goes nowhere a page may follow: any scheme but
 * http, https and mailto, an address of another host without a scheme, or a path out of the repository. */
export function targetOf(address: string, place: Place | null): Target | null {
  if (address.startsWith("#")) {
    const name = decoded(address.slice(1));
    return name === null ? null : { kind: "heading", href: `#md-${slug(name)}` };
  }
  if (/^(https?|mailto):/i.test(address)) {
    return { kind: "outside", href: address };
  }
  // A scheme of any other kind, another host, or a control or backslash a browser would read as one.
  if (/^[a-z][a-z0-9+.-]*:|^[/\\]{2}|[\\\s]|\p{Control}/iu.test(address)) {
    return null;
  }
  return place === null ? null : inside(address, place);
}
