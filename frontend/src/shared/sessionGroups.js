import { stateLabels } from './pullRequest.js'
import { workspaceSidebarOrder } from './appearance.js'

// The Board's columns, in order.
export const stageGroups = [
  { id: 'todo', name: 'To do' },
  { id: 'progress', name: 'In progress' },
  { id: 'needs', name: 'Needs you' },
  { id: 'review', name: 'In review' },
  { id: 'done', name: 'Done' },
]
export const pullRequestGroups = [
  ...['open', 'draft', 'merged', 'closed'].map((id) => ({ id, name: stateLabels[id] })),
  { id: 'none', name: 'No pull request' },
]

// A merged or closed pull request finishes a session. Otherwise a session waiting for input comes first,
// then a working agent, then an open pull request. Launched sessions without one stay in progress.
export function sessionStage(session, pullRequestState) {
  if (pullRequestState === 'merged' || pullRequestState === 'closed') return 'done'
  const active = session.running && !session.restored
  if (active && session.activity === 'waiting') return 'needs'
  if (active && session.activity === 'working') return 'progress'
  if (pullRequestState === 'open' || pullRequestState === 'draft') return 'review'
  return !session.hasLaunched && !session.running ? 'todo' : 'progress'
}

// Sidebar grouping choices. Project groups by workspace and is offered only while every workspace is listed.
export const sidebarGroupings = [
  { id: 'none', name: 'None' },
  { id: 'status', name: 'Status' },
  { id: 'pr', name: 'PR' },
  { id: 'project', name: 'Project' },
]
export function sidebarGroupingOptions(arcMode) {
  return arcMode ? sidebarGroupings.filter((option) => option.id !== 'project') : sidebarGroupings
}
// The stored preference is empty for Project, the original sidebar. Arc Mode shows one workspace,
// so there it means None.
export function sidebarGrouping(preference, arcMode) {
  const id = preference || 'project'
  return arcMode && id === 'project' ? 'none' : id
}

// Non-empty groups of items ({ session }) in display order; pullRequestState(session) returns
// the loaded state or undefined.
export function groupSessions(items, by, pullRequestState) {
  const groups = by === 'status' ? stageGroups : by === 'pr' ? pullRequestGroups : null
  if (!groups) return [{ id: 'all', name: '', items }]
  const key = (session) => {
    const state = pullRequestState(session)
    return by === 'status' ? sessionStage(session, state) : groups.some((g) => g.id === state) ? state : 'none'
  }
  return groups
    .map((group) => ({ ...group, items: items.filter((item) => key(item.session) === group.id) }))
    .filter((group) => group.items.length)
}

// Sidebar rows for the sessions of workspaces, in sidebar order and ignoring folders. Status and PR put
// a { groupHeader } row before each non-empty group; None lists the sessions alone.
export function sidebarGroupRows(workspaces, by, pullRequestState) {
  const items = (workspaces || []).flatMap((workspace) =>
    workspaceSidebarOrder(workspace)
      .flatMap((row) =>
        row.folderHeader ? (workspace.sessions || []).filter((session) => session.folderID === row.id) : [row],
      )
      .filter((row) => !row.view && !row.scratchpad)
      .map((session) => ({ workspace, session })),
  )
  return groupSessions(items, by, pullRequestState).flatMap((group) => [
    ...(group.name
      ? [
          {
            id: `group:${by}:${group.id}`,
            groupHeader: true,
            by,
            group: group.id,
            name: group.name,
            count: group.items.length,
          },
        ]
      : []),
    ...group.items.map((item) => item.session),
  ])
}
