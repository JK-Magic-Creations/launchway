package api

// routes is every route of the server, from each file that lists some.
func (s *Server) routes() []route {
	var all []route
	for _, part := range [][]route{s.mainRoutes(), s.laterRoutes(), s.configRoutes(), s.squadronRoutes(), s.insightsRoutes(), s.flowRoutes(), s.cacheRoutes(), s.historyRoutes(), s.pipelineImportRoutes(), s.launchRoutes(), s.pipelineHeadRoutes(),
		s.approvalSettingsRoutes(), s.forgeRoutes(), s.rollbackRoutes(), s.encryptionRoutes(), s.localRoutes(), s.queueRoutes(), s.starterRoutes(), s.registryRoutes(), s.toggleRoutes(), s.toggleSDKRoutes(), s.eventRoutes(), s.eventSourceRoutes(), s.runTriggerRoutes(), s.standardsRoutes(), s.releaseRoutes(), s.releaseManageRoutes(), s.graphRoutes(), s.graphFollowRoutes(), s.cacRoutes(), s.workRoutes(), s.inspectRoutes(), s.workloadRoutes(), s.homeRoutes(), s.summaryRoutes(), s.organizeRoutes(), s.searchRoutes(), s.activityRoutes(), s.serviceAccountRoutes(), s.dashboardRoutes(), s.repoCredentialRoutes(), s.signingRoutes(), s.noticeRoutes(), s.accountRoutes(), s.peopleRoutes(), s.warmRoutes()} {
		all = append(all, part...)
	}
	all = append(all, s.repoListRoutes()...)    // the Repositories list (repo_list.go)
	all = append(all, s.outsideHostRoutes()...) // outside Git hosts (outside_hosts.go)
	all = append(all, s.guideRoutes()...)       // the first-run guide (guide_routes.go)
	all = append(all, s.stepRoutes()...)        // a library's custom steps (steps.go)
	all = append(all, s.appConfigRoutes()...)   // application configuration (appconfig.go)
	all = append(all, s.openFeatureRoutes()...) // OFREP, flagd and the runner's delivery calls (openfeature.go)
	all = append(all, s.inventoryRoutes()...)   // Projects as application services and their components (inventory.go)
	all = append(all, s.changeRoutes()...)      // change records (changes.go)
	all = append(all, s.incidentRoutes()...)    // incidents (incidents.go)
	all = append(all, s.calendarRoutes()...)    // the change calendar and freezes (change_calendar.go)
	return all
}

// The routes of built-in accounts (local_*.go). The sign-in, setup and link
// routes are public: they are how someone becomes signed in, and each checks
// its own secret (a password, the setup code, a one-time link) and is
// rate limited.
func (s *Server) localRoutes() []route {
	return []route{
		{"GET /api/v1/setup", public, "", s.setupStatus},
		{"POST /api/v1/setup/begin", public, "", s.setupBegin},
		{"POST /api/v1/setup/complete", public, "", s.setupComplete},
		{"POST /api/v1/auth/local/signin", public, "", s.localSignIn},
		{"POST /api/v1/auth/local/second-factor", public, "", s.localSecondFactor},
		{"POST /api/v1/auth/link", public, "", s.linkInfo},
		{"POST /api/v1/auth/link/begin", public, "", s.acceptBegin},
		{"POST /api/v1/auth/link/complete", public, "", s.acceptComplete},

		{"GET /api/v1/account", signedIn, "", s.accountView},
		{"POST /api/v1/account/password", signedIn, "auth.local.password_changed", s.changePassword},
		{"POST /api/v1/account/second-factor", signedIn, "auth.local.second_factor_begin", s.secondFactorBegin},
		{"POST /api/v1/account/second-factor/confirm", signedIn, "auth.local.second_factor_added", s.secondFactorConfirm},
		{"DELETE /api/v1/account/second-factor", signedIn, "auth.local.second_factor_removed", s.secondFactorRemove},
		{"POST /api/v1/account/recovery-codes", signedIn, "auth.local.recovery_codes_renewed", s.newRecoveryCodes},
		{"POST /api/v1/account/sign-out-everywhere", signedIn, "auth.sign_out_everywhere", s.signOutEverywhere},

		// An installation without sign-in asks for it from the warning on every page.
		{"POST /api/v1/auth/setup-now", administer, "auth.setup_now", s.setupSignInNow},

		{"GET /api/v1/users", administer, "", s.listUsers},
		{"POST /api/v1/users", administer, "user.invite", s.inviteUser},
		{"POST /api/v1/users/{name}/reset", administer, "user.reset", s.resetUser},
		{"POST /api/v1/users/{name}", administer, "user.change", s.changeUser},
		{"DELETE /api/v1/users/{name}", administer, "user.delete", s.deleteUser},
		{"POST /api/v1/users/{name}/sign-out", administer, "user.sign_out", s.signOutUser},
	}
}
