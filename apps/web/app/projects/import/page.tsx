import { SiteHeader } from "@/components/layout/site-header";
import { SiteFooter } from "@/components/layout/site-footer";
import { GitHubConnectionsPage } from "@/components/github/github-connections-page";

export default function ImportProjectPage() {
  return (
    <>
      <a
        className="fixed z-100 left-4 -top-20 px-4 py-2.5 bg-primary text-on-primary rounded-lg font-semibold no-underline focus:top-3"
        href="#main-content"
      >
        Skip to content
      </a>
      <SiteHeader workspace />
      <main
        id="main-content"
        className="flex-1 w-[min(1120px,calc(100%-32px))] md:w-[min(1120px,calc(100%-64px))] mx-auto pt-8 pb-16 flex flex-col gap-7"
      >
        <div>
          <div className="flex flex-wrap items-center gap-2 mb-3 text-muted text-[13px] font-medium">
            <a className="text-link no-underline hover:underline" href="/projects">
              ← Back to My projects
            </a>
          </div>
          <h1 className="font-display text-[clamp(1.5rem,2.5vw,2rem)] font-semibold leading-[1.19] tracking-[-0.015em] m-0">
            Start a project
          </h1>
          <p className="text-sm leading-[21px] text-muted mt-1.5 mb-0">
            Linked projects are added to My Projects. Choose when to share the project with campus; GitHub controls access to its source.
          </p>
        </div>

        <div className="w-full max-w-3xl">
          <section className="min-w-0 max-w-full bg-surface border-2 border-link rounded-2xl p-6 flex flex-col gap-4">
            <div>
              <h2 className="text-[22px] font-semibold leading-7 tracking-[-0.01em] mt-1 mb-0">
                Import from GitHub
              </h2>
            </div>
            <p className="text-sm leading-[21px] text-muted m-0">
              Keep your Git remote and perform Git writes, issues, and PR reviews on GitHub. PeerGit
              displays authorized code and synchronized evidence.
            </p>
            <GitHubConnectionsPage />
          </section>

        </div>
      </main>
      <SiteFooter />
    </>
  );
}
