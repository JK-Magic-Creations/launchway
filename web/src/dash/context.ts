import { useEffect, useState } from "react";

/** The columns of the grid at this width: four, two on a tablet, one on a phone. */
const columns = (): number => (typeof matchMedia !== "function" ? 4 : matchMedia("(max-width: 640px)").matches ? 1 : matchMedia("(max-width: 1100px)").matches ? 2 : 4);

export function useColumns(): number {
  const [n, set] = useState(columns);
  useEffect(() => {
    const on = () => set(columns());
    window.addEventListener("resize", on);
    return () => window.removeEventListener("resize", on);
  }, []);
  return n;
}
