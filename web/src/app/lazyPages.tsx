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
const OrganizationTrailLoaded = lazy(() =>
  import("../pages/organization/Trail.tsx").then((m) => ({ default: m.Trail })),
);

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
