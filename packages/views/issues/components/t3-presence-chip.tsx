"use client";

import { createContext, useContext } from "react";
import { useQuery } from "@tanstack/react-query";
import { api } from "@multica/core/api";
import { useWorkspaceId } from "@multica/core/hooks";
import { issueRouteRef, useWorkspacePaths } from "@multica/core/paths";
import { useActorName } from "@multica/core/workspace/hooks";
import { ActorAvatar } from "@multica/ui/components/common/actor-avatar";
import { Spinner } from "@multica/ui/components/ui/spinner";
import { Popover, PopoverContent, PopoverTrigger } from "@multica/ui/components/ui/popover";
import { cn } from "@multica/ui/lib/utils";
import { useT } from "../../i18n";
import { AppLink } from "../../navigation";

export const T3PresenceEnabled = createContext(true);

export function T3PresenceChip({
  memberId,
  issueId,
  projectId,
}: {
  memberId?: string;
  issueId?: string;
  projectId?: string;
}) {
  const wsId = useWorkspaceId();
  const visible = useContext(T3PresenceEnabled);
  const { data, isError } = useQuery({
    queryKey: ["t3-presence", wsId],
    queryFn: () => api.getT3Presence(wsId),
    enabled: !!wsId && visible,
    staleTime: 5_000,
    refetchInterval: 10_000,
    refetchOnWindowFocus: "always",
    retry: false,
    gcTime: 0,
  });
  const rows = data?.filter(
    (row) =>
      (!memberId || row.member === memberId) &&
      (!issueId || row.issue === issueId) &&
      (!projectId || row.project === projectId),
  );
  if (!visible || isError || !rows?.length) return null;
  return <PresenceDetails rows={rows} detail={!!issueId} />;
}

function PresenceDetails({
  rows,
  detail,
}: {
  rows: Awaited<ReturnType<typeof api.getT3Presence>>;
  detail: boolean;
}) {
  const { t } = useT("issues");
  const paths = useWorkspacePaths();
  const { getActorName, getActorInitials, getActorAvatarUrl } = useActorName();
  const members = [...new Set(rows.map((row) => row.member))];
  const first = members[0]!;
  const running = rows.some((row) => row.status === "running");
  const label =
    members.length === 1
      ? t(($) => (running ? $.t3_presence.working : $.t3_presence.waiting), {
          name: getActorName("member", first),
        })
      : t(($) => $.t3_presence.team, { count: members.length });
  const avatar = (member: string) => (
    <ActorAvatar
      name={getActorName("member", member)}
      initials={getActorInitials("member", member)}
      avatarUrl={getActorAvatarUrl("member", member) ?? undefined}
      size="sm"
    />
  );

  return (
    <Popover>
      <PopoverTrigger
        openOnHover
        delay={150}
        closeDelay={200}
        render={
          <button
            type="button"
            aria-label={label}
            className={cn(
              "relative flex h-7 min-w-0 items-center gap-1.5 rounded-md px-1.5 text-caption font-medium focus-visible:ring-2 focus-visible:ring-ring",
              running
                ? "bg-brand/4 text-brand hover:bg-brand/8 dark:bg-brand/8 dark:hover:bg-brand/14"
                : "bg-muted text-muted-foreground hover:bg-accent",
            )}
          />
        }
      >
        {avatar(first)}
        <span className={detail ? "hidden max-w-48 truncate md:inline" : "hidden"}>{label}</span>
        <span className={detail ? "md:hidden" : undefined}>
          {t(($) => $.t3_presence.compact, { count: members.length })}
        </span>
        {running && <Spinner aria-hidden="true" role={undefined} aria-label={undefined} className="size-3.5 text-brand" />}
      </PopoverTrigger>
      <PopoverContent align="end" className="w-80">
        <div className="mb-2 text-caption font-medium text-muted-foreground">
          {t(($) => $.t3_presence.team, { count: members.length })}
        </div>
        <div className="grid max-h-72 gap-1 overflow-y-auto">
          {rows.map((row) => {
            const key = row.member + ":" + row.issue;
            const content = (
              <>
                {avatar(row.member)}
                <span className="min-w-0 flex-1">
                  <span className="block truncate font-medium">
                    {getActorName("member", row.member)}
                  </span>
                  {!detail && (
                    <span className="block truncate text-muted-foreground">
                      {row.identifier} · {row.title}
                    </span>
                  )}
                </span>
                <span className={row.status === "running" ? "text-brand" : "text-muted-foreground"}>
                  {t(($) =>
                    row.status === "running" ? $.t3_presence.running : $.t3_presence.pending,
                  )}
                </span>
              </>
            );
            const style = "flex min-w-0 items-center gap-2 rounded-md px-1.5 py-1 text-caption";
            return detail ? (
              <div key={key} className={style}>
                {content}
              </div>
            ) : (
              <AppLink
                key={key}
                href={paths.issueDetail(
                  issueRouteRef({ id: row.issue, identifier: row.identifier }),
                )}
                className={cn(style, "hover:bg-accent")}
              >
                {content}
              </AppLink>
            );
          })}
        </div>
      </PopoverContent>
    </Popover>
  );
}
