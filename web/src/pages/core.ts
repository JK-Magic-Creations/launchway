import { membersAddress, trailAddress } from "../access/memberSession.ts";
import { definePages } from "../app/define.ts";
import {
  LazyAbout,
  LazyExplorer,
  LazyIdentityProviders,
  LazyInstallationTrail,
  LazyOperationPage,
  LazyOperatorAccount,
  LazyOperatorOrganization,
  LazyOrganizationTrail,
  LazyRegister,
  LazyStations,
} from "../app/lazyPages.tsx";
import { pipelineListPages, pipelineSamplePages, pipelineServerPages } from "../pipelines/pages.ts";
import { projectSamplePages } from "../projects/pages.ts";
import { repositoryListPages, repositorySamplePages, repositoryServerPages } from "../repositories/pages.ts";
import { Home } from "./Home.tsx";
import { Join } from "./Join.tsx";
import { DeployKeys } from "./keys/DeployKeys.tsx";
import { SshKeys } from "./keys/SshKeys.tsx";
import { learnListPages, learnSamplePages } from "./learn/pages.ts";
import { OrganizationSignIn } from "./OrganizationSignIn.tsx";
import { CreateOrganization } from "./operator/NewOrganization.tsx";
import { Organizations } from "./operator/Organizations.tsx";
import { Account as MemberAccount } from "./organization/Account.tsx";
import { Members } from "./organization/Members.tsx";
import { ProviderReturn } from "./ProviderReturn.tsx";
import { Recover } from "./Recover.tsx";
import { Settings } from "./Settings.tsx";
import { Setup } from "./Setup.tsx";
import { SignIn } from "./SignIn.tsx";
import { LazyDelegate } from "./delegation/LazyDelegate.tsx";
import { LazyTokens } from "./tokens/LazyTokens.tsx";

/** The pages of the application. The Projects pages are in it only when the build shows sample data: no operation of the server
 * gives their content yet. */
export const pages = definePages([
  { path: "/", title: "Home", component: Home, visitor: true, nav: { label: "Home", icon: "home", order: 10 } },
  // The test of the flag is written out in each place, not called, so that a build without it can see the sample pages are never
  // there and leaves them, and what only they use (the editor, the YAML reader), out of the bundle.
  ...(import.meta.env.VITE_SAMPLE_DATA === "1" ? projectSamplePages : []),
  ...repositoryListPages,
  ...(import.meta.env.VITE_SAMPLE_DATA === "1" ? repositorySamplePages : repositoryServerPages),
  ...pipelineListPages,
  ...(import.meta.env.VITE_SAMPLE_DATA === "1" ? pipelineSamplePages : pipelineServerPages),
  ...learnListPages,
  ...(import.meta.env.VITE_SAMPLE_DATA === "1" ? learnSamplePages : []),
  {
    path: "/api-explorer",
    title: "API explorer",
    component: LazyExplorer,
    nav: { label: "API", icon: "code", order: 60 },
  },
  {
    path: "/api-explorer/:operation",
    title: "API operation",
    component: LazyOperationPage,
  },
  {
    path: "/settings",
    title: "Settings",
    component: Settings,
    nav: { label: "Settings", icon: "gear", order: 90, below: true },
  },
  {
    path: "/installation",
    title: "This installation",
    component: LazyAbout,
    settings: {
      section: "installation",
      label: "This installation",
      icon: "info",
      description: "What this server offers, from the contract it serves.",
      order: 10,
    },
  },
  { path: "/register", title: "Register", component: LazyRegister, visitor: true },
  { path: "/sign-in", title: "Sign in", component: SignIn, visitor: true },
  { path: "/setup", title: "Set up with a host code", component: Setup, visitor: true },
  { path: "/organization/sign-in", title: "Sign in to an Organization", component: OrganizationSignIn, visitor: true },
  {
    path: "/sign-in/return/:organization/:connection",
    title: "Back from your identity provider",
    component: ProviderReturn,
    visitor: true,
  },
  { path: "/join", title: "Join an Organization", component: Join, visitor: true },
  { path: "/recover", title: "Recover access with a host code", component: Recover, visitor: true },
  {
    path: "/operator/organizations",
    title: "Organizations",
    component: Organizations,
    access: "operator",
    settings: {
      section: "installation",
      label: "Organizations",
      icon: "building",
      description: "Make an Organization, and suspend, resume or delete one.",
      order: 20,
    },
  },
  {
    path: "/operator/organizations/new",
    title: "Create an Organization",
    component: CreateOrganization,
    access: "operator",
  },
  {
    path: "/operator/organizations/:id",
    title: "Organization",
    component: LazyOperatorOrganization,
    access: "operator",
  },
  {
    path: "/operator/trail",
    title: "Installation trail",
    component: LazyInstallationTrail,
    access: "operator",
    settings: {
      section: "installation",
      label: "Installation trail",
      icon: "trail",
      description: "What the operator and the servers did, in order.",
      order: 30,
    },
  },
  {
    path: "/operator/account",
    title: "Your account",
    component: LazyOperatorAccount,
    access: "operator",
    settings: {
      section: "installation",
      label: "Your operator account",
      icon: "key",
      description: "Your passkeys and the places you are signed in as the operator.",
      order: 40,
    },
  },
  {
    path: "/o/:slug/members",
    title: "Members",
    component: Members,
    access: "member",
    settings: {
      section: "organization",
      label: "Members",
      icon: "people",
      description: "Who belongs to the Organization, and who is an Owner.",
      order: 10,
      address: membersAddress,
    },
  },
  {
    path: "/o/:slug/trail",
    title: "Audit trail",
    component: LazyOrganizationTrail,
    access: "member",
    settings: {
      section: "organization",
      label: "Audit trail",
      icon: "trail",
      description: "What happened in the Organization, who did it and when.",
      order: 20,
      address: trailAddress,
    },
  },
  {
    path: "/stations",
    title: "Stations",
    component: LazyStations,
    access: "member",
    nav: { label: "Stations", icon: "device", order: 50 },
    settings: {
      section: "organization",
      label: "Stations",
      icon: "device",
      description: "The machines that run your pipeline work, and which are connected.",
      order: 22,
    },
  },
  {
    path: "/account/ssh-keys",
    title: "SSH keys",
    component: SshKeys,
    access: "member",
    settings: {
      section: "organization",
      label: "SSH keys",
      icon: "key",
      description: "The keys you push and pull with over SSH.",
      order: 31,
    },
  },
  {
    path: "/identity-providers",
    title: "Identity providers",
    component: LazyIdentityProviders,
    access: "member",
    settings: {
      section: "organization",
      label: "Identity providers",
      icon: "shield",
      description: "Let members sign in with their company account, beside their passkeys.",
      order: 23,
    },
  },
  { path: "/delegate", title: "Let a token decide for you", component: LazyDelegate, access: "member" },
  {
    path: "/account/tokens",
    title: "Access tokens",
    component: LazyTokens,
    access: "member",
    settings: {
      section: "organization",
      label: "Access tokens",
      icon: "key",
      description: "What Git and your programs sign in with over HTTPS.",
      order: 32,
    },
  },
  {
    path: "/deploy-keys",
    title: "Deploy keys",
    component: DeployKeys,
    access: "member",
    settings: {
      section: "organization",
      label: "Deploy keys",
      icon: "link",
      description: "Keys for programs that clone named repositories, read only by default.",
      order: 21,
    },
  },
  {
    path: "/account",
    title: "Your account",
    component: MemberAccount,
    access: "member",
    settings: {
      section: "organization",
      label: "Your account",
      icon: "key",
      description: "Your passkeys, your SSH keys and the places you are signed in.",
      order: 30,
    },
  },
]);
