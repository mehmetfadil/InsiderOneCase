import { inject, type InjectionKey } from 'vue'

/** What the interface shows only while the in-memory backend runs. */
export interface Demo {
  briefs: { label: string; brief: string }[]
  setOnline(online: boolean): void
}

export const demoKey: InjectionKey<Demo> = Symbol('demo')

export const useDemo = () => inject(demoKey, null)
