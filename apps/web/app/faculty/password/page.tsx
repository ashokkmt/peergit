import type { Metadata } from "next";
import { FacultyPassword } from "@/components/staff/access";

export const metadata: Metadata = { referrer: "no-referrer" };

export default function FacultyPasswordPage() {
  return <FacultyPassword />;
}
