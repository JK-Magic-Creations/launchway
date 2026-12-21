/** Bar shows how much of a whole is used or done, with the numbers in words for who cannot see the bar. */
export function Bar({ label, value, max }: { readonly label: string; readonly value: number; readonly max: number }) {
  return <progress className="bar" aria-label={label} value={value} max={max} />;
}
