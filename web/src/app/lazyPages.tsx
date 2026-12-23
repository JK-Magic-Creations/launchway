import { lazy, type ReactNode, Suspense } from "react";
import { Loading } from "../kit/Loading.tsx";
import { part } from "./lazyPart.tsx";

// The pages that the first screen does not need are loaded when they are first opened, so that the bundle of the first screen holds
// what the first screen needs (WD-70). Until a page arrives it says it is loading.
function Wait({ children }: { readonly children: ReactNode }) {
  return <Suspense fallback={<Loading what="the page" />}>{children}</Suspense>;
}

const AboutLoaded = lazy(() => part(import("../pages/About.tsx")).then((m) => ({ default: m.About })));
const ExplorerLoaded = lazy(() =>
  part(import("../pages/explorer/Explorer.tsx")).then((m) => ({ default: m.Explorer })),
);
const OperationPageLoaded = lazy(() =>
  part(import("../pages/explorer/OperationPage.tsx")).then((m) => ({ default: m.OperationPage })),
);
const OperatorAccountLoaded = lazy(() =>
  part(import("../pages/operator/Account.tsx")).then((m) => ({ default: m.Account })),
);
const OperatorOrganizationLoaded = lazy(() =>
  part(import("../pages/operator/Organization.tsx")).then((m) => ({ default: m.Organization })),
);
const InstallationTrailLoaded = lazy(() =>
  part(import("../pages/operator/Trail.tsx")).then((m) => ({ default: m.Trail })),
);
const IdentityProvidersLoaded = lazy(() =>
  part(import("../pages/organization/IdentityProviders.tsx")).then((m) => ({ default: m.IdentityProviders })),
);
const StationsLoaded = lazy(() =>
  part(import("../pages/stations/Stations.tsx")).then((m) => ({ default: m.Stations })),
);
const RepositoryLoaded = lazy(() =>
  part(import("../repositories/ServerRepository.tsx")).then((m) => ({ default: m.ServerRepository })),
);
const PipelineLoaded = lazy(() =>
  part(import("../pipelines/ServerPages.tsx")).then((m) => ({ default: m.ServerPipeline })),
);
const NewPipelineLoaded = lazy(() =>
  part(import("../pipelines/ServerPages.tsx")).then((m) => ({ default: m.NewPipeline })),
);
const RunLoaded = lazy(() => part(import("../pipelines/ServerPages.tsx")).then((m) => ({ default: m.ServerRun })));
// The sample page of a run is loaded the same way, so that nothing they share with the real pages (the runway's drawing,
// the file reader) is held by the first screen's script through the sample pages' import.
const SampleRunLoaded = /* @__PURE__ */ lazy(() =>
  part(import("../pipelines/RunPage.tsx")).then((m) => ({ default: m.RunPage })),
);
const OrganizationTrailLoaded = lazy(() =>
  part(import("../pages/organization/Trail.tsx")).then((m) => ({ default: m.Trail })),
);

const FrontLoaded = lazy(() => part(import("../front/Front.tsx")).then((m) => ({ default: m.Front })));
const RegisterLoaded = lazy(() => part(import("../front/Register.tsx")).then((m) => ({ default: m.Register })));

export function LazyFront() {
  return (
    <Wait>
      <FrontLoaded />
    </Wait>
  );
}

export function LazyRegister() {
  return (
    <Wait>
      <RegisterLoaded />
    </Wait>
  );
}

export function LazyAbout() {
  return (
    <Wait>
      <AboutLoaded />
    </Wait>
  );
}

export function LazyExplorer() {
  return (
    <Wait>
      <ExplorerLoaded />
    </Wait>
  );
}

export function LazyOperationPage() {
  return (
    <Wait>
      <OperationPageLoaded />
    </Wait>
  );
}

export function LazyOperatorAccount() {
  return (
    <Wait>
      <OperatorAccountLoaded />
    </Wait>
  );
}

export function LazyOperatorOrganization() {
  return (
    <Wait>
      <OperatorOrganizationLoaded />
    </Wait>
  );
}

export function LazyInstallationTrail() {
  return (
    <Wait>
      <InstallationTrailLoaded />
    </Wait>
  );
}

export function LazyOrganizationTrail() {
  return (
    <Wait>
      <OrganizationTrailLoaded />
    </Wait>
  );
}

export function LazyIdentityProviders() {
  return (
    <Wait>
      <IdentityProvidersLoaded />
    </Wait>
  );
}

export function LazyStations() {
  return (
    <Wait>
      <StationsLoaded />
    </Wait>
  );
}

export function LazyRepository() {
  return (
    <Wait>
      <RepositoryLoaded />
    </Wait>
  );
}

export function LazyPipeline() {
  return (
    <Wait>
      <PipelineLoaded />
    </Wait>
  );
}

export function LazyRun() {
  return (
    <Wait>
      <RunLoaded />
    </Wait>
  );
}

export function LazyNewPipeline() {
  return (
    <Wait>
      <NewPipelineLoaded />
    </Wait>
  );
}

export function LazySampleRun() {
  return (
    <Wait>
      <SampleRunLoaded />
    </Wait>
  );
}
