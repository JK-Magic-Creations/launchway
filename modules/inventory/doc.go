// Package inventory is the upper record of what an Organization runs: its Products, the facts it keeps of each Project (what the
// Project is for, who is accountable, who supports it, how important it is, which Product it is part of, its tags and links), the
// stars of its members and the searchable list of Projects that the Projects page reads. The Project itself is the kernel's: this
// module adds facts to it and never makes a second kind of Project. An Organization with no Product still lists its Projects, and
// the default Project is listed as the place where nothing has a Project yet.
//
// Every function that works for an Organization takes the unit of work the kernel made for it, and every change is recorded in the
// same transaction. A fact a person wrote is marked manual, so what the platform fills in on its own can never replace it.
package inventory
