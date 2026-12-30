"use client";

import { signInWithGitHub } from "@/app/auth/oauth";
import { GitHubSignInButton } from "@/app/components/auth/sign_in_buttons";
import { navigateTo } from "@/app/utils/navigation";

export default function GitHubSignIn() {
  const doGitHubLogin = async () => {
    const { origin } = new URL(window.location.href);
    const { url, error } = await signInWithGitHub({
      clientId: process.env.NEXT_PUBLIC_OAUTH_GITHUB_KEY,
      options: {
        redirectTo: `${origin}/auth/callback/github`,
        next: "",
      },
    });

    if (error) {
      console.error(`failed to login using GitHub`, error);
      return;
    }

    if (url) {
      navigateTo(url);
    }
  };

  return <GitHubSignInButton onClick={doGitHubLogin} />;
}
