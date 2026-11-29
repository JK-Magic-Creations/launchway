import { Markdown } from "../../markdown";
import type { BodyProps } from "../contract";

/** A team's text, written in Markdown; only safe formatting is shown. */
export default function Note({ settings }: BodyProps<null>) {
  const text = typeof settings.text === "string" ? settings.text : "";
  return text ? <Markdown text={text} /> : <p className="wempty">This note is empty. Choose Customize, then Edit.</p>;
}
