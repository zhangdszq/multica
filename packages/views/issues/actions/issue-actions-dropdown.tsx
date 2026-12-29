"use client";

import { useState, type MouseEvent, type ReactElement, type ReactNode } from "react";
import type { Issue } from "@multica/core/types";
import {
  DropdownMenu,
  DropdownMenuTrigger,
  DropdownMenuContent,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
} from "@multica/ui/components/ui/dropdown-menu";
import { ImageIcon as Images, ArrowLeftRight as MoveHorizontal } from "@multica/ui/icons";
import {
  ISSUE_BODY_WIDTH_OPTIONS,
  isIssueBodyWidth,
  useIssueBodyWidthStore,
  ISSUE_IMAGE_COLUMN_OPTIONS,
  isIssueImageColumns,
  useIssueImageLayoutStore,
} from "@multica/core/issues/stores";
import { shouldOpenRowMenu, useRowMenu } from "../../common/point-menu";
import { isDesktopShell } from "../../platform/local-directory";
import { useIssueActions } from "./use-issue-actions";
import {
  IssueActionsMenuItems,
  dropdownPrimitives,
} from "./issue-actions-menu-items";
import { useT } from "../../i18n";

interface IssueActionsDropdownProps {
  issue: Issue;
  /** A single React element cloned by Base UI as the trigger (via `render` prop). */
  trigger: ReactElement;
  align?: "start" | "end" | "center";
  /** If set, leave the page after the issue is deleted — back to wherever the
   *  user came from, or to this path when there is no in-app history. */
  onDeletedFallbackPath?: string;
  /** The reader's archived inbox notification for this issue; adds "Restore to inbox". */
  archivedInboxItemId?: string;
  /** Adds "Show in sidebar". */
  onShowInSidebar?: () => void;
  /** Open state shared with a right-click surface, which opens this same
   *  menu at the cursor via `openAtPointer`. */
  rowMenu?: ReturnType<typeof useRowMenu>;
  /** Optional items prepended above the issue actions (e.g. Inbox notification actions). */
  leadingItems?: ReactNode;
}

/**
 * Opens an issue page's ⋯ menu at the cursor on a right-click in the page
 * body. Desktop only for now: web keeps the browser's own menu there.
 * Content with a menu of its own — comments, rows, links, fields, selected
 * text — keeps it.
 */
export function useIssuePageMenu() {
  const rowMenu = useRowMenu();
  const onContextMenu = (event: MouseEvent) => {
    if (!isDesktopShell() || !shouldOpenRowMenu(event, { deferToContent: true })) return;
    rowMenu.openAtPointer(event);
  };
  return { rowMenu, onContextMenu };
}

export function IssueActionsDropdown({
  issue,
  trigger,
  align = "end",
  onDeletedFallbackPath,
  archivedInboxItemId,
  onShowInSidebar,
  rowMenu,
  leadingItems,
}: IssueActionsDropdownProps) {
  const { t } = useT("issues");
  const actions = useIssueActions(issue);
  const bodyWidth = useIssueBodyWidthStore((state) => state.width);
  const setBodyWidth = useIssueBodyWidthStore((state) => state.setWidth);
  const bodyWidthLabels = {
    narrow: t(($) => $.actions.body_width_narrow),
    normal: t(($) => $.actions.body_width_normal),
    wide: t(($) => $.actions.body_width_wide),
  };
  const imageColumns = useIssueImageLayoutStore((state) => state.columns);
  const setImageColumns = useIssueImageLayoutStore((state) => state.setColumns);
  const imageColumnLabels = {
    "1": t(($) => $.actions.image_layout_one_column),
    "2": t(($) => $.actions.image_layout_two_columns),
    "3": t(($) => $.actions.image_layout_three_columns),
  } as const;
  const [ownOpen, setOwnOpen] = useState(false);
  const open = rowMenu ? rowMenu.menu.open : ownOpen;
  const atPoint = !!rowMenu?.menu.point;
  const close = () => {
    if (rowMenu) rowMenu.setMenu((menu) => ({ ...menu, open: false }));
    else setOwnOpen(false);
  };

  // The outer `relative inline-flex` is the picker's anchor box: the
  // absolute, pointer-events-none span inside `triggerRender` fills it, so
  // the popover positions itself relative to the dropdown's 3-dot button
  // without us having to thread a ref through Base UI's anchor API.
  return (
    <DropdownMenu open={open} onOpenChange={rowMenu ? rowMenu.onOpenChange : setOwnOpen}>
      <DropdownMenuTrigger render={trigger} />
      <DropdownMenuContent
        align={atPoint ? "start" : align}
        anchor={rowMenu?.anchor}
        className="w-auto min-w-56 max-w-[min(26rem,calc(100vw-1rem))]"
      >
        {leadingItems}
        <DropdownMenuSub>
          <DropdownMenuSubTrigger>
            <MoveHorizontal className="h-3.5 w-3.5" />
            {t(($) => $.actions.body_width)}
          </DropdownMenuSubTrigger>
          <DropdownMenuSubContent>
            <DropdownMenuRadioGroup
              value={bodyWidth}
              onValueChange={(value) => {
                if (isIssueBodyWidth(value)) setBodyWidth(value);
              }}
            >
              {ISSUE_BODY_WIDTH_OPTIONS.map((width) => (
                <DropdownMenuRadioItem key={width} value={width}>
                  {bodyWidthLabels[width]}
                </DropdownMenuRadioItem>
              ))}
            </DropdownMenuRadioGroup>
          </DropdownMenuSubContent>
        </DropdownMenuSub>
        <DropdownMenuSub>
          <DropdownMenuSubTrigger>
            <Images className="h-3.5 w-3.5" />
            {t(($) => $.actions.image_layout)}
          </DropdownMenuSubTrigger>
          <DropdownMenuSubContent>
            <DropdownMenuRadioGroup
              value={imageColumns}
              onValueChange={(value) => {
                if (isIssueImageColumns(value)) setImageColumns(value);
              }}
            >
              {ISSUE_IMAGE_COLUMN_OPTIONS.map((columns) => (
                <DropdownMenuRadioItem key={columns} value={columns}>
                  {columns === "auto"
                    ? t(($) => $.actions.image_layout_auto)
                    : imageColumnLabels[columns]}
                </DropdownMenuRadioItem>
              ))}
            </DropdownMenuRadioGroup>
          </DropdownMenuSubContent>
        </DropdownMenuSub>
        <IssueActionsMenuItems
          issue={issue}
          actions={actions}
          primitives={dropdownPrimitives}
          onClose={close}
          onDeletedFallbackPath={onDeletedFallbackPath}
          archivedInboxItemId={archivedInboxItemId}
          onShowInSidebar={onShowInSidebar}
        />
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
