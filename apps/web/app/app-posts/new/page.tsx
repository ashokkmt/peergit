import { NewAppPost } from "@/components/collaboration/app-posts";

export default async function NewTestingPage({ searchParams }: { searchParams: Promise<{ project?: string }> }) {
  const { project } = await searchParams;
  return <NewAppPost project={typeof project === "string" ? project : undefined} />;
}
