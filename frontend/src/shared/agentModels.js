import { call } from './api'

// Model catalogs come from the installed CLIs, once per agent and account per app run.
const catalogs = new Map()
export function launchOptions(agent, profile = '') {
  const key = JSON.stringify([agent, profile])
  if (!catalogs.has(key))
    catalogs.set(
      key,
      call('AgentLaunchOptions', agent, profile).catch((error) => {
        catalogs.delete(key)
        throw error
      }),
    )
  return catalogs.get(key)
}
