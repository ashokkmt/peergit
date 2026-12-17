import { AppPost } from "@/components/collaboration/app-posts";

export default async function TestingPage({ params, searchParams }: {
  params: Promise<{ id: string }>;
  searchParams: Promise<{ feedback?: string }>;
}) {
  const [{ id }, { feedback }] = await Promise.all([params, searchParams]);
  return <AppPost id={id} feedbackID={typeof feedback === "string" ? feedback : undefined} />;
}
