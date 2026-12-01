import { clsx, type ClassValue } from 'clsx'
import { twMerge } from 'tailwind-merge'

/** Joins class names, letting a later Tailwind utility replace an earlier one it conflicts with (shadcn's cn). */
export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs))
}
