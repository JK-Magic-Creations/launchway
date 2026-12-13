import { definePages } from "../app/define.ts";
import { About } from "./About.tsx";
import { Explorer } from "./explorer/Explorer.tsx";
import { OperationPage } from "./explorer/OperationPage.tsx";
import { Home } from "./Home.tsx";
import { Join } from "./Join.tsx";
import { OrganizationSignIn } from "./OrganizationSignIn.tsx";
import { Account } from "./operator/Account.tsx";
import { CreateOrganization } from "./operator/NewOrganization.tsx";
import { Organization } from "./operator/Organization.tsx";
import { Organizations } from "./operator/Organizations.tsx";
import { Trail as InstallationTrail } from "./operator/Trail.tsx";
import { Account as MemberAccount } from "./organization/Account.tsx";
import { Members } from "./organization/Members.tsx";
import { Open } from "./organization/Open.tsx";
import { Trail } from "./organization/Trail.tsx";
import { Recover } from "./Recover.tsx";
import { Setup } from "./Setup.tsx";
import { SignIn } from "./SignIn.tsx";

/** The pages of the application. */
export const pages = definePages([
  { path: "/", title: "Home", component: Home, nav: { label: "Home", icon: "home", order: 10 } },
  {
    path: "/installation",
    title: "This installation",
    component: About,
    nav: { label: "This installation", icon: "info", order: 20 },
  },
  {
    path: "/api-explorer",
    title: "API explorer",
    component: Explorer,
    nav: { label: "API explorer", icon: "code", order: 30 },
  },
  { path: "/api-explorer/:operation", title: "API operation", component: OperationPage },
  { path: "/sign-in", title: "Sign in", component: SignIn },
  { path: "/setup", title: "Set up with a host code", component: Setup },
  { path: "/organization/sign-in", title: "Sign in to an Organization", component: OrganizationSignIn },
  { path: "/join", title: "Join an Organization", component: Join },
  { path: "/recover", title: "Recover access with a host code", component: Recover },
  {
    path: "/operator/organizations",
    title: "Organizations",
    component: Organizations,
    access: "operator",
    nav: { label: "Organizations", icon: "building", order: 10, section: "operator" },
  },
  {
    path: "/operator/organizations/new",
    title: "Create an Organization",
    component: CreateOrganization,
    access: "operator",
  },
  { path: "/operator/organizations/:id", title: "Organization", component: Organization, access: "operator" },
  {
    path: "/operator/trail",
    title: "Installation trail",
    component: InstallationTrail,
    access: "operator",
    nav: { label: "Installation trail", icon: "trail", order: 15, section: "operator" },
  },
  {
    path: "/operator/account",
    title: "Your account",
    component: Account,
    access: "operator",
    nav: { label: "Your operator account", icon: "key", order: 20, section: "operator" },
  },
  { path: "/organization", title: "Open your Organization", component: Open, access: "member" },
  { path: "/o/:slug/members", title: "Members", component: Members, access: "member" },
  { path: "/o/:slug/trail", title: "Audit trail", component: Trail, access: "member" },
  {
    path: "/account",
    title: "Your account",
    component: MemberAccount,
    access: "member",
    nav: { label: "Your account in the Organization", icon: "key", order: 20, section: "organization" },
  },
]);
