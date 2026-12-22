import { lazy, type ReactNode, Suspense } from "react";
import { Loading } from "../kit/Loading.tsx";

// The pages that the first screen does not need are loaded when they are first opened, so that the bundle of the first screen holds
// what the first screen needs (WD-70). Until a page arrives it says it is loading.
function Wait({ children }: { readonly children: ReactNode }) {
  return <Suspense fallback={<Loading what="the page" />}>{children}</Suspense>;
}

const AboutLoaded = lazy(() => import("../pages/About.tsx").then((m) => ({ default: m.About })));
const ExplorerLoaded = lazy(() => import("../pages/explorer/Explorer.tsx").then((m) => ({ default: m.Explorer })));
const OperationPageLoaded = lazy(() =>
  import("../pages/explorer/OperationPage.tsx").then((m) => ({ default: m.OperationPage })),
);
const OperatorAccountLoaded = lazy(() => import("../pages/operator/Account.tsx").then((m) => ({ default: m.Account })));
const OperatorOrganizationLoaded = lazy(() =>
  import("../pages/operator/Organization.tsx").then((m) => ({ default: m.Organization })),
);
const InstallationTrailLoaded = lazy(() => import("../pages/operator/Trail.tsx").then((m) => ({ default: m.Trail })));
const IdentityProvidersLoaded = lazy(() =>
  import("../pages/organization/IdentityProviders.tsx").then((m) => ({ default: m.IdentityProviders })),
);
const StationsLoaded = lazy(() => import("../pages/stations/Stations.tsx").then((m) => ({ default: m.Stations })));
const RepositoryLoaded = lazy(() =>
  import("../repositories/ServerRepository.tsx").then((m) => ({ default: m.ServerRepository })),
);
const PipelineLoaded = lazy(() => import("../pipelines/ServerPages.tsx").then((m) => ({ default: m.ServerPipeline })));
const RunLoaded = lazy(() => import("../pipelines/ServerPages.tsx").then((m) => ({ default: m.ServerRun })));
// The sample pages of a pipeline and of a run are loaded the same way, so that nothing they share with the real pages (the runway's drawing,
// the file reader) is held by the first screen's script through the sample pages' import.
const SamplePipelineLoaded = /* @__PURE__ */ lazy(() =>
  import("../pipelines/PipelinePage.tsx").then((m) => ({ default: m.PipelinePage })),
);
const SampleRunLoaded = /* @__PURE__ */ lazy(() =>
  import("../pipelines/RunPage.tsx").then((m) => ({ default: m.RunPage })),
);
const OrganizationTrailLoaded = lazy(() =>
  import("../pages/organization/Trail.tsx").then((m) => ({ default: m.Trail })),
);

const FrontLoaded = lazy(() => import("../front/Front.tsx").then((m) => ({ default: m.Front })));
const RegisterLoaded = lazy(() => import("../front/Register.tsx").then((m) => ({ default: m.Register })));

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

export function LazySamplePipeline() {
  return (
    <Wait>
      <SamplePipelineLoaded />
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
