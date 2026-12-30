import { Button } from "../button";
import Image from "next/image";
import { type ComponentProps } from "react";

type SignInButtonProps = Pick<
  ComponentProps<typeof Button>,
  "type" | "onClick"
>;

export function GoogleSignInButton(props: SignInButtonProps) {
  return (
    <Button
      variant="outline"
      size={"lg"}
      className="justify-center w-full font-display border-2 border-border"
      {...props}
    >
      <Image
        src="/images/google_logo.svg"
        width={24}
        height={24}
        className="w-4 h-4"
        alt={"Google logo"}
      />
      <span> Sign in with Google</span>
    </Button>
  );
}

export function GitHubSignInButton(props: SignInButtonProps) {
  return (
    <Button
      variant="outline"
      size={"lg"}
      className="group justify-center w-full font-display border-2 border-border"
      {...props}
    >
      <Image
        src="/images/github_logo_black.svg"
        width={24}
        height={24}
        className="w-4 h-4 dark:hidden"
        alt={"GitHub logo"}
      />
      <Image
        src="/images/github_logo_white.svg"
        width={24}
        height={24}
        className="w-4 h-4 hidden dark:block"
        alt={"GitHub logo"}
      />
      <span> Sign in with GitHub</span>
    </Button>
  );
}
