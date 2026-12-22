import { cleanup, fireEvent, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, expect, it, vi } from "vitest";
import { renderWithI18n } from "../../test/i18n";
import { NavigationProvider, type NavigationAdapter } from "../../navigation";
import { T3PresenceChip, T3PresenceEnabled } from "./t3-presence-chip";

const getT3Presence = vi.hoisted(() => vi.fn());
vi.mock("@multica/core/api", () => ({ api: { getT3Presence } }));
vi.mock("@multica/core/hooks", () => ({ useWorkspaceId: () => "ws" }));
vi.mock("@multica/core/paths", async (original) => {
  const actual = await original<typeof import("@multica/core/paths")>();
  return { ...actual, useWorkspacePaths: () => actual.paths.workspace("demo") };
});
vi.mock("@multica/core/workspace/hooks", () => ({
  useActorName: () => ({
    getActorName: (_: string, id: string) => id,
    getActorInitials: () => "M",
    getActorAvatarUrl: () => undefined,
  }),
}));

const adapter: NavigationAdapter = {
  pathname: "/demo/issues",
  searchParams: new URLSearchParams(),
  hash: "",
  push: vi.fn(),
  replace: vi.fn(),
  back: vi.fn(),
  getShareableUrl: (path) => path,
};

function show(props: { issueId?: string; projectId?: string; memberId?: string }, active = true) {
  const client = new QueryClient();
  renderWithI18n(
    <QueryClientProvider client={client}>
      <NavigationProvider value={adapter}>
        <T3PresenceEnabled value={active}>
          <T3PresenceChip {...props} />
        </T3PresenceEnabled>
      </NavigationProvider>
    </QueryClientProvider>,
    { locale: "zh-Hans" },
  );
  return client;
}

const activity = {
  issue: "i1",
  identifier: "DEMO-1",
  member: "Pat",
  project: "p",
  status: "running",
  title: "Search",
};
afterEach(cleanup);

it("distinguishes waiting from work and clears an expired issue without agent controls", async () => {
  getT3Presence
    .mockResolvedValueOnce([activity])
    .mockResolvedValueOnce([{ ...activity, status: "waiting" }])
    .mockResolvedValueOnce([]);
  const client = show({ issueId: "i1" });
  expect(await screen.findByRole("button", { name: "Pat 的 T3 Agent 在工作" })).toBeTruthy();
  await client.invalidateQueries();
  expect(await screen.findByRole("button", { name: "Pat 的 T3 Agent 在等待" })).toBeTruthy();
  await client.invalidateQueries();
  await vi.waitFor(() => expect(screen.queryByRole("button")).toBeNull());
});

it("groups by member and links only to tasks from the selected project", async () => {
  getT3Presence.mockResolvedValueOnce([
    activity,
    { ...activity, issue: "i2", identifier: "DEMO-2", status: "waiting" },
    { ...activity, issue: "i3", identifier: "DEMO-3", project: "other", member: "Other" },
  ]);
  show({ projectId: "p" });
  fireEvent.click(await screen.findByRole("button", { name: "Pat 的 T3 Agent 在工作" }));
  const links = await screen.findAllByRole("link");
  expect(links.map((el) => el.getAttribute("href"))).toEqual([
    "/demo/issues/DEMO-1",
    "/demo/issues/DEMO-2",
  ]);
  expect(screen.queryByText("Other")).toBeNull();
});

it("limits the people view to the selected member", async () => {
  getT3Presence.mockResolvedValueOnce([
    activity,
    { ...activity, member: "Lee", status: "waiting" },
  ]);
  show({ memberId: "Lee" });
  expect(await screen.findByRole("button", { name: "Lee 的 T3 Agent 在等待" })).toBeTruthy();
});

it("pauses presence requests in a hidden board", () => {
  getT3Presence.mockClear();
  show({}, false);
  expect(getT3Presence).not.toHaveBeenCalled();
});
