"use client";

import { AcademicPortal } from "@/components/academic/academic-portal";
import { PBLWorkspace } from "@/components/academic/pbl-workspace";
import { PBLRegistrations } from "@/components/academic/pbl-registrations";
import { StaffGate } from "./access";

type Screen = "faculty" | "programs" | "coordinator" | "registrations" | "mentor";

export function FacultyWorkspace({ screen }: { screen: Screen }) {
  return (
    <StaffGate
      kind="faculty"
      coordinate={screen === "coordinator" || screen === "registrations"}
      navItems={(user) => [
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
          id: "mentor",
          label: "Assigned PBL teams",
          href: "/faculty/reviews",
          active: screen === "mentor",
        },
        ...(user.pbl_coordinator
          ? [
              {
                id: "coordinator",
                label: "PBL coordination",
                href: "/faculty/pbl",
                badge: "Grant",
                active: screen === "coordinator",
              },
              {
                id: "registrations",
                label: "PBL registrations",
                href: "/faculty/pbl/registrations",
                active: screen === "registrations",
              },
            ]
          : []),
        {
          id: "security",
          label: "Security",
          href: "/faculty/settings",
          active: false,
        },
      ]}
    >
      {(_csrf, user) =>
        screen === "faculty" || screen === "programs" ? (
          <AcademicPortal
            section={screen}
            staff
            pblCoordinator={Boolean(user.pbl_coordinator)}
          />
        ) : screen === "registrations" ? (
          <PBLRegistrations />
        ) : (
          <PBLWorkspace mode={screen} />
        )
      }
    </StaffGate>
  );
}
