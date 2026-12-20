import { Card } from "../../kit/Card.tsx";
import { Grid, Page, Stack } from "../../kit/layout.tsx";
import { Pill } from "../../kit/Pill.tsx";
import { SampleBadge } from "../../projects/parts.tsx";

type Platform = { readonly id: string; readonly name: string; readonly install: string; readonly checksum: string };

type Product = {
  readonly id: string;
  readonly title: string;
  readonly lead: string;
  readonly platforms: readonly [Platform, ...Platform[]];
};

// Sample data: the real releases, their install commands and their checksums come from the release operations when they exist.
const products: readonly Product[] = [
  {
    id: "cli",
    title: "The command line",
    lead: "Run Launchway from a terminal: sign in, push, watch a run, call the API.",
    platforms: [
      {
        id: "linux-amd64",
        name: "Linux, 64-bit Intel or AMD",
        install: "curl -fsSL https://downloads.example.com/launchway/install.sh | sh",
        checksum:
          "sha256  3f1c9a7e0b52d4a8c6e19f03b7a24d58e1c0a9b6f7d2358c4e6a01b9d7f3c2e8  launchway_linux_amd64.tar.gz",
      },
      {
        id: "linux-arm64",
        name: "Linux, 64-bit Arm",
        install: "curl -fsSL https://downloads.example.com/launchway/install.sh | sh",
        checksum:
          "sha256  8b2e4d6f1a3c5e7092b4d6f8a1c3e5079b2d4f6a8c1e3507a9b2d4f6e8a0c1b3  launchway_linux_arm64.tar.gz",
      },
      {
        id: "macos",
        name: "macOS, Apple silicon and Intel",
        install: "brew install launchway",
        checksum:
          "sha256  c4a6e8f0b2d4a6c8e0f2b4d6a8c0e2f4b6d8a0c2e4f6b8d0a2c4e6f8b0d2a4c6  launchway_darwin_universal.tar.gz",
      },
      {
        id: "windows",
        name: "Windows",
        install: "winget install Launchway.Launchway",
        checksum:
          "sha256  1d3f5a7c9e1b3d5f7a9c1e3b5d7f9a1c3e5b7d9f1a3c5e7b9d1f3a5c7e9b1d3f  launchway_windows_amd64.zip",
      },
    ],
  },
  {
    id: "station",
    title: "The Station",
    lead: "The machine that runs your pipelines. Install it where the work should happen, then join it to a pool with a one-time code.",
    platforms: [
      {
        id: "linux-amd64",
        name: "Linux, 64-bit Intel or AMD",
        install: "curl -fsSL https://downloads.example.com/station/install.sh | sh",
        checksum:
          "sha256  5e7a9c1b3d5f7a9c1e3b5d7f9a1c3e5b7d9f1a3c5e7b9d1f3a5c7e9b1d3f5a7c  station_linux_amd64.tar.gz",
      },
      {
        id: "linux-arm64",
        name: "Linux, 64-bit Arm",
        install: "curl -fsSL https://downloads.example.com/station/install.sh | sh",
        checksum:
          "sha256  9a1c3e5b7d9f1a3c5e7b9d1f3a5c7e9b1d3f5a7c9e1b3d5f7a9c1e3b5d7f9a1c  station_linux_arm64.tar.gz",
      },
    ],
  },
];

/** ownPlatform is the id of the platform a visitor is on, from what the browser says of itself: the download to lead with. */
function ownPlatform(agent: string): string {
  if (/windows/i.test(agent)) {
    return "windows";
  }
  if (/macintosh|mac os/i.test(agent)) {
    return "macos";
  }
  return /aarch64|arm64|armv8/i.test(agent) ? "linux-arm64" : "linux-amd64";
}

function PlatformCard({
  platform,
  focal,
  own,
}: {
  readonly platform: Platform;
  readonly focal: boolean;
  readonly own: boolean;
}) {
  return (
    <Card title={platform.name} span={6} focal={focal}>
      {own ? (
        <p>
          <Pill tone="info">Your platform</Pill>
        </p>
      ) : null}
      <p className="dl-label">Install</p>
      <pre className="dl-code">
        <code>{platform.install}</code>
      </pre>
      <p className="dl-label">
        Checksum <Pill>SHA-256</Pill>
      </p>
      <pre className="dl-code">
        <code>{platform.checksum}</code>
      </pre>
    </Card>
  );
}

/** Downloads is the command line and the Station: the download for the visitor's own platform first, with the command to install it
 * and the checksum to check it against, and the other platforms behind a click. The commands and checksums here are sample data
 * until releases are served by the server. */
export function Downloads() {
  const mine = ownPlatform(navigator.userAgent);
  return (
    <Page
      title="Downloads"
      lead="Install the command line, or a Station. Each download has a checksum: check it before you run anything."
      badge={<SampleBadge />}
    >
      {products.map((p, n) => {
        const own = p.platforms.find((pl) => pl.id === mine) ?? p.platforms[0];
        const others = p.platforms.filter((pl) => pl !== own);
        return (
          <section key={p.id} className="downloads" aria-labelledby={`dl-${p.id}`}>
            <h2 id={`dl-${p.id}`}>{p.title}</h2>
            <p className="lead">{p.lead}</p>
            <Stack>
              <Grid>
                <PlatformCard platform={own} focal={n === 0} own={own.id === mine} />
              </Grid>
              <details className="help">
                <summary>Other platforms</summary>
                <Grid>
                  {others.map((pl) => (
                    <PlatformCard key={pl.id} platform={pl} focal={false} own={false} />
                  ))}
                </Grid>
              </details>
            </Stack>
          </section>
        );
      })}
    </Page>
  );
}
