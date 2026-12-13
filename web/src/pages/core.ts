import { definePages } from "../app/define.ts";
import { About } from "./About.tsx";
import { Home } from "./Home.tsx";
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
]);
