// Package inventory keeps the inventory of Squadrons: application services, their components, who owns them and where
// they may deploy, and the connection to a CMDB that may be in charge of it (docs/guide/projects.md).
//
// A small installation never configures anything: Refresh makes components from the repositories, pipelines and
// images Launchway already knows. An installation with a CMDB names one provider (ServiceNow, a generic REST service,
// or a step that runs code) and Sync reads application services and components from it. A sync never overwrites a
// value a person set in Launchway, or one it finds changed in the CMDB: it records the difference for a person.
package inventory
