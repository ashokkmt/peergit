"use client";

import { AcademicPortal } from "@/components/academic/academic-portal";
import { PBLWorkspace } from "@/components/academic/pbl-workspace";
import { StaffGate, StaffSignOut } from "./access";

type Screen = "faculty" | "programs" | "coordinator" | "mentor";

export function FacultyWorkspace({ screen }: { screen: Screen }) {
  return <StaffGate kind="faculty" coordinate={screen === "coordinator"}>{(csrf, user) => <>
    <header className="border-b border-hairline bg-surface">
      <div className="mx-auto flex w-full max-w-6xl flex-wrap items-center justify-between gap-4 px-4 py-3 sm:px-6">
        <nav aria-label="Faculty workspace" className="flex flex-wrap items-center gap-x-4 gap-y-2 text-sm font-medium">
          <a className="text-link hover:underline" href="/faculty">Faculty workspace</a>
          <a className="text-link hover:underline" href="/faculty/programs">Programs and reviews</a>
          <a className="text-link hover:underline" href="/faculty/reviews">Assigned PBL teams</a>
          <a className="text-link hover:underline" href="/faculty/settings">Security settings</a>
          {user.pbl_coordinator && <a className="text-link hover:underline" href="/faculty/pbl">PBL coordination</a>}
        </nav>
        <StaffSignOut csrf={csrf} kind="faculty" />
      </div>
    </header>
    {screen === "faculty" || screen === "programs" ? <AcademicPortal section={screen} staff /> : <PBLWorkspace mode={screen} />}
  </>}</StaffGate>;
}
