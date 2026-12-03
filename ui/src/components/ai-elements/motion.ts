// A collapsible panel opening and closing: its height (Base UI sets
// --collapsible-panel-height) and a fade, on the Nebari motion tokens. Base
// UI marks the first and last frame with data-starting-style and
// data-ending-style, where Radix used data-state. No motion when the person
// asks for less.
export const PANEL_MOTION =
  "h-(--collapsible-panel-height) overflow-hidden transition-[height,opacity] duration-(--duration-base) ease-(--ease-standard) data-starting-style:h-0 data-starting-style:opacity-0 data-ending-style:h-0 data-ending-style:opacity-0 motion-reduce:transition-none";
