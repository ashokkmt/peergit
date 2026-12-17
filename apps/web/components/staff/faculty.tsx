"use client";

import { AcademicPortal } from "@/components/academic/academic-portal";
import { StaffGate } from "./access";

type Screen = "faculty" | "programs";

export function FacultyWorkspace({ screen }: { screen: Screen }) {
  return (
    <StaffGate
      kind="faculty"
      navItems={() => [
        {
          id: "faculty",
          label: "My work",
          href: "/faculty",
          active: screen === "faculty",
        },
        {
          id: "programs",
          label: "Programs & reviews",
          href: "/faculty/programs",
          active: screen === "programs",
        },
        {
          id: "security",
          label: "Security",
          href: "/faculty/settings",
          active: false,
        },
      ]}
    >
      {() => <AcademicPortal section={screen} staff />}
    </StaffGate>
  );
}
