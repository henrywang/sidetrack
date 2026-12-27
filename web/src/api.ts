export type Status = 'todo' | 'doing' | 'review' | 'done'
export interface Task {
  id: number; title: string; details: string; kind: 'task' | 'issue'; status: Status; priority: string
  due: string; repeat: string; project_id: number; sprint_id: number; assignee: string
  labels: number[]; blocked_by: number[]; created: string; created_by: string; updated: string; done: string
  question: string; needs: '' | 'review' | 'question'; track: string; agent_seen: string
}
export interface Entry { id: number; author: string; agent: boolean; kind: 'comment' | 'question' | 'event'; text: string; created: string; edited: string; answered: boolean }
export interface Project { id: number; name: string; slug: string; repo: string }
export interface Folders { path: string; parent: string; folders: { name: string; path: string; repo: boolean }[] }
export interface Repo {
  branch: string; upstream: string; ahead: number; behind: number; changed: number; web: string
  commits: { hash: string; title: string; author: string; when: string }[]
}
export interface Sprint { id: number; name: string; start: string; end: string; finished: boolean }
export interface Label { id: number; name: string }
export interface Agent { id: number; name: string; can_finish: boolean; seen: string }
export interface Rolled { copy_id: number; due: string; status: Status; next: string }
export interface Quick { title: string; due: string; repeat: string; priority: string; project_id: number; labels: number[] }
export interface Data {
  rev: number; today: string; version: string; computer: string; finished: number
  tasks: Task[]; projects: Project[]; sprints: Sprint[]; labels: Label[]; agents: Agent[]
}
export type Patch = Partial<Pick<Task, 'title' | 'details' | 'kind' | 'status' | 'priority' | 'due' | 'repeat' | 'project_id' | 'sprint_id' | 'assignee' | 'labels' | 'blocked_by'>>
export interface Saved { task: Task; rolled: Rolled | null }

const token = document.querySelector<HTMLMetaElement>('meta[name=token]')?.content ?? ''

export class Unreachable extends Error {}

export async function api<T = unknown>(method: 'GET' | 'POST' | 'PATCH' | 'DELETE', path: string, body?: unknown): Promise<T> {
  let r: Response
  try {
    r = await fetch('/api/' + path, { method, headers: { 'X-Sidetrack': token }, body: body === undefined ? undefined : JSON.stringify(body) })
  } catch {
    throw new Unreachable("Sidetrack isn't running. Start it with: st serve")
  }
  const data = await r.json().catch(() => ({ error: 'Sidetrack sent an answer this page couldn\'t read.' }))
  if (!r.ok) throw new Error(data.error)
  return data as T
}
