// Writes the generated client, src/api/contract.gen.ts, from the contract (make generate). It is committed, and the generated
// gate (web/gates/generated.ts) fails when it differs from what the contract generates.
import { generate } from "./contract.ts";

generate();
