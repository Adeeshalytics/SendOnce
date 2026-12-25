import { forward } from "@/lib/gateway";

export const GET = (request: Request) =>
  forward(`/v1/actions?state=${encodeURIComponent(new URL(request.url).searchParams.get("state") ?? "UNKNOWN")}`);
