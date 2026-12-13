import { definePages } from "../app/define.ts";
import { About } from "./About.tsx";
import { Home } from "./Home.tsx";
import { Account } from "./operator/Account.tsx";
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
  { path: "/sign-in", title: "Sign in", component: SignIn },
  { path: "/setup", title: "Set up with a host code", component: Setup },
  {
    path: "/operator/account",
    title: "Your account",
    component: Account,
    access: "operator",
    nav: { label: "Your account", icon: "key", order: 10, section: "operator" },
  },
]);
