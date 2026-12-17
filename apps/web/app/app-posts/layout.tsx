import type { ReactNode } from "react";
import { SiteHeader } from "@/components/layout/site-header";
import { SiteFooter } from "@/components/layout/site-footer";

export default function AppPostsLayout({ children }: { children: ReactNode }) {
  return <>
    <a href="#app-posts-content" className="fixed left-4 -top-20 z-100 rounded-lg bg-primary px-4 py-2.5 text-on-primary focus:top-3">Skip to content</a>
    <SiteHeader workspace />
    <main id="app-posts-content" className="mx-auto flex w-full max-w-3xl flex-1 flex-col gap-5 px-4 py-8 sm:px-6">{children}</main>
    <SiteFooter />
  </>;
}
