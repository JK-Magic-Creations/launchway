import { useEffect, useState } from "react";
import { api, type Project } from "../api";
import { StartDialog } from "../components/StartRun";
import { ErrorBox } from "../components/ui";

/** The run form of one pipeline file: the same form as the repository page, with its inputs. */
export default function RunDialog({ repo, file, onClose }: { repo: string; file: string; onClose: () => void }) {
  const [p, setP] = useState<Project | null>(null);
  const [err, setErr] = useState<unknown>(null);
  useEffect(() => { api.project(repo).then(setP, setErr); }, [repo]);
  if (err) return <ErrorBox error={err} />;
  return p ? <StartDialog project={p} file={file} onClose={onClose} /> : null;
}
