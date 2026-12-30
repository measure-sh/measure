"use client";

import { encodeOAuthState } from "@/app/auth/oauth";
import { GoogleSignInButton } from "@/app/components/auth/sign_in_buttons";
import { navigateTo } from "@/app/utils/navigation";

const googleClientID = process.env.NEXT_PUBLIC_OAUTH_GOOGLE_KEY;

export default function GoogleSignIn() {
  const doGoogleLogin = async () => {
    const { origin } = new URL(window.location.href);
    const state = encodeOAuthState("");

    await fetch("/api/auth/google", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ type: "init", state }),
    });

    const url = new URL("https://accounts.google.com/o/oauth2/v2/auth");
    url.searchParams.set("client_id", googleClientID || "");
    url.searchParams.set("redirect_uri", `${origin}/auth/callback/google`);
    url.searchParams.set("state", state);
    url.searchParams.set("response_type", "code");
    url.searchParams.set("scope", "openid email profile");
    url.searchParams.set("access_type", "offline");
    url.searchParams.set("prompt", "consent");
    navigateTo(url.toString());
  };

  return <GoogleSignInButton onClick={doGoogleLogin} />;
}
