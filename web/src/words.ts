import type { Data, Sprint, Task } from './api'

export const STATUS = { todo: 'To do', doing: 'Doing', review: 'Review', done: 'Done' } as const
export const REPEAT: Record<string, string> = { day: 'every day', weekday: 'every weekday', week: 'every week', month: 'every month' }

const day = (d: string) => { const [y, m, n] = d.split('-').map(Number); return Date.UTC(y, m - 1, n) / 864e5 }
export const daysFrom = (a: string, b: string) => day(b) - day(a)
export const plural = (n: number, word: string) => `${n} ${word}${n === 1 ? '' : 's'}`
export const capital = (s: string) => s.charAt(0).toUpperCase() + s.slice(1)

export function shortDate(d: string, today: string) {
  const options: Intl.DateTimeFormatOptions = { month: 'short', day: 'numeric', timeZone: 'UTC' }
  if (d.slice(0, 4) !== today.slice(0, 4) && Math.abs(daysFrom(today, d)) > 90) options.year = 'numeric'
  return new Date(day(d) * 864e5).toLocaleDateString('en-US', options)
}
export function dueText(d: string, today: string) {
  const n = daysFrom(today, d)
  if (n === 0) return 'today'
  if (n === 1) return 'tomorrow'
  if (n === -1) return 'yesterday'
  if (n > 1 && n < 7) return new Date(day(d) * 864e5).toLocaleDateString('en-US', { weekday: 'long', timeZone: 'UTC' })
  return shortDate(d, today)
}
export function ago(stamp: string) {
  const min = Math.floor((Date.now() - Date.parse(stamp)) / 60000)
  if (min < 1) return 'just now'
  if (min < 60) return `${min} min ago`
  if (min < 24 * 60) return `${plural(Math.floor(min / 60), 'hour')} ago`
  return `${plural(Math.floor(min / 1440), 'day')} ago`
}
export function moment(stamp: string) {
  const d = new Date(stamp), now = new Date()
  const time = d.toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' })
  if (d.toDateString() === now.toDateString()) return time
  return d.toLocaleDateString('en-US', { month: 'short', day: 'numeric', year: d.getFullYear() === now.getFullYear() ? undefined : 'numeric' }) + ', ' + time
}

export const isAgent = (name: string) => name !== '' && name !== 'you'
export const current = (s: Sprint, today: string) => !s.finished && s.start <= today && s.end >= today
export const ended = (s: Sprint, today: string) => !s.finished && s.end < today
export function sprintDates(s: Sprint, today: string) {
  const left = daysFrom(today, s.end), wait = daysFrom(today, s.start)
  const state = s.finished ? 'finished' : left < 0 ? 'ended, not finished' : wait > 0 ? `starts in ${plural(wait, 'day')}` : left === 0 ? 'last day' : `${plural(left, 'day')} left`
  return `${shortDate(s.start, today)} to ${shortDate(s.end, today)}, ${state}`
}

/** One line about who has a task and what they're doing. */
export function whoLine(t: Task, tasks: Task[]) {
  if (t.status === 'done') return ''
  if (t.needs === 'question') return `${capital(t.assignee || 'agent')}: has a question`
  if (t.needs === 'review') return isAgent(t.assignee) ? `${t.assignee}: needs your review` : 'Needs your review'
  if (t.blocked_by.length) return 'Waits for ' + t.blocked_by.map(id => tasks.find(x => x.id === id)?.title ?? id).join(', ')
  if (isAgent(t.assignee)) return t.status === 'doing' ? `${t.assignee}: active ${t.agent_seen ? ago(t.agent_seen) : 'soon'}` : `${t.assignee}: not started`
  return ''
}
export const needing = (d: Data) => d.tasks.filter(t => t.needs)
