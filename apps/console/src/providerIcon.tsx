import { GitHubIcon, GoogleIcon, MailIcon, SlackIcon } from "@humagen/renderweb";
import type { ReactNode } from "react";

/** A provider's own mark, for the ones the console knows. */
export function providerIcon(id: string, size = 16): ReactNode {
  if (id === "google") return <GoogleIcon size={size} />;
  if (id === "github") return <GitHubIcon size={size} />;
  if (id === "slack") return <SlackIcon size={size} />;
  if (id === "email") return <MailIcon size={size} />;
  return null;
}
