/** sampleDataOn says whether this build shows labeled sample data where the server has no operation yet. It is on only when the
 * build was made with VITE_SAMPLE_DATA=1, for a development instance; a production build never has it, and what it would show
 * is left out of the bundle. It is read where it is used, so a test can turn it on and off. */
export function sampleDataOn(): boolean {
  return import.meta.env.VITE_SAMPLE_DATA === "1";
}
