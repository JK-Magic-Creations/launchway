import { defineModule } from "../app/define.ts";
import { About } from "./About.tsx";
import { Home } from "./Home.tsx";
import { SignIn } from "./SignIn.tsx";

/** The pages of the core: they need no module, and every one is public. */
export const core = defineModule({
  name: "core",
  pages: [
    { path: "/", title: "Home", access: "public", component: Home, nav: { label: "Home", icon: "home", order: 10 } },
    {
      path: "/installation",
      title: "This installation",
      access: "public",
      component: About,
      nav: { label: "This installation", icon: "info", order: 20 },
    },
    { path: "/sign-in", title: "Sign in", access: "public", component: SignIn },
  ],
});
