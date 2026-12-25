import { NextResponse } from "next/server";
import { forward, isJson } from "@/lib/gateway";

export async function POST(request: Request, { params }: { params: Promise<{ id: string }> }) {
  if (!isJson(request)) return NextResponse.json({ message: "JSON only" }, { status: 415 });
  const { id } = await params;
  return forward(`/v1/actions/${encodeURIComponent(id)}/release`, { method: "POST", body: await request.text() });
}
