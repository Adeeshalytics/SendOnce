import { NextResponse } from "next/server";
import { forward, isJson } from "@/lib/gateway";

type Context = { params: Promise<{ id: string; decision: string }> };

export async function POST(request: Request, { params }: Context) {
  if (!isJson(request)) return NextResponse.json({ message: "JSON only" }, { status: 415 });
  const { id, decision } = await params;
  if (decision !== "release" && decision !== "confirm") {
    return NextResponse.json({ message: "Unknown decision" }, { status: 404 });
  }
  return forward(`/v1/actions/${encodeURIComponent(id)}/${decision}`, { method: "POST", body: await request.text() });
}
