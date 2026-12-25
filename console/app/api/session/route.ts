import { cookies } from "next/headers";
import { NextResponse } from "next/server";
import { callGateway, COOKIE, forward, isJson } from "@/lib/gateway";

export const GET = () => forward("/v1/me");

export async function POST(request: Request) {
  if (!isJson(request)) return NextResponse.json({ message: "JSON only" }, { status: 415 });
  const { token } = (await request.json().catch(() => ({}))) as { token?: unknown };
  if (typeof token !== "string" || !/^[\x21-\x7e]+$/.test(token)) {
    return NextResponse.json({ message: "Enter your reviewer token" }, { status: 400 });
  }
  let res: Response;
  try {
    res = await callGateway("/v1/me", token);
  } catch {
    return NextResponse.json({ message: "The gateway did not answer" }, { status: 502 });
  }
  const me = (await res.json()) as { name?: string; reviewer?: boolean };
  if (!res.ok || !me.reviewer) {
    return NextResponse.json({ message: "That is not a valid reviewer token" }, { status: 401 });
  }
  (await cookies()).set(COOKIE, token, {
    httpOnly: true, sameSite: "strict", secure: process.env.NODE_ENV === "production", path: "/", maxAge: 8 * 3600,
  });
  return NextResponse.json(me);
}

export async function DELETE() {
  (await cookies()).delete(COOKIE);
  return NextResponse.json({});
}
