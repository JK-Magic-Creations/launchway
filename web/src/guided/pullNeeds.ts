// A pull request that waits on a person, as GET /api/v1/pulls/inbox lists it (a review asked of you or your groups, changes
// asked on your own pull request, your own taken out of a merge queue). The Open pull requests widget draws them.

export interface InboxItem { repository: string; number: number; title: string; kind: string; why: string }
