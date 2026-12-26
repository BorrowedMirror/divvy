import { useCallback, useEffect, useRef, useState } from "react";

import { useTranslation } from "react-i18next";

import { Spinner } from "@components/ui";
import { useSettingsQuery } from "@hooks/queries";
import { useCommand } from "@hooks/useCommand";
import { cx } from "@lib/cx";
import { STAT_GROUPS, formatChange } from "@lib/pob";
import type {
  Comparison_Serialize,
  IpcError_Serialize,
  ParsedItem_Serialize,
  SlotComparison_Serialize,
  Verdict,
} from "@src/bindings";
import { commands } from "@src/bindings";

type State =
  | { phase: "loading" }
  | { phase: "ready"; comparison: Comparison_Serialize }
  | { phase: "error"; error: IpcError_Serialize };

const VERDICT: Record<Verdict, string> = {
  upgrade: "bg-good/20 text-good",
  downgrade: "bg-bad/20 text-bad",
  trade_off: "bg-warn/20 text-warn",
  similar: "bg-surface-3 text-muted",
  equipped: "bg-surface-3 text-muted",
  unclear: "bg-surface-3 text-fg",
};

const ARROW: Partial<Record<Verdict, string>> = {
  upgrade: "M6 10V2M2.5 5.5L6 2l3.5 3.5",
  downgrade: "M6 2v8M2.5 6.5L6 10l3.5-3.5",
  trade_off: "M1 6h10M3.5 3.5L1 6l2.5 2.5M8.5 3.5L11 6 8.5 8.5",
};

function VerdictPill({ verdict }: { verdict: Verdict }) {
  const { t } = useTranslation();
  const arrow = ARROW[verdict];
  // The hidden text gives every pill the width of the longest of these words.
  const sizer = [t("pob.verdict.upgrade"), t("pob.verdict.downgrade"), t("pob.verdict.trade_off")].join("\n");
  return (
    <span
      data-testid="verdict"
      data-sizer={sizer}
      className={cx(
        "ml-auto inline-flex shrink-0 flex-col items-center rounded-full px-2 py-0.5 font-medium",
        // The padding is the arrow and its gap.
        "before:invisible before:h-0 before:overflow-hidden before:pl-[15px] before:whitespace-pre before:content-[attr(data-sizer)]",
        VERDICT[verdict],
      )}
    >
      <span className="flex items-center gap-1">
        {arrow && (
          <svg
            viewBox="0 0 12 12"
            width="11"
            height="11"
            fill="none"
            stroke="currentColor"
            strokeWidth="1.7"
            strokeLinecap="round"
            strokeLinejoin="round"
            aria-hidden="true"
          >
            <path d={arrow} />
          </svg>
        )}
        {t(`pob.verdict.${verdict}`)}
      </span>
    </span>
  );
}

/**
 * The item against the build open in PoB Redux. `asked`: it is all the panel shows; next to a price
 * check a closed PoB Redux shows nothing, as playing without it is normal.
 */
export function BuildCompare({ item, asked }: { item: ParsedItem_Serialize; asked: boolean }) {
  const { t } = useTranslation();
  const bothSlots = useSettingsQuery().data?.pob.both_slots;
  const [answer, setAnswer] = useState<{ item: ParsedItem_Serialize; state: State } | null>(null);
  const seqRef = useRef(0);
  // Every copied item is a new object, so an answer for the previous one does not match.
  const state: State = answer?.item === item ? answer.state : { phase: "loading" };

  const compare = useCallback(async () => {
    const id = ++seqRef.current;
    const res = await commands.compareBuild();
    if (id !== seqRef.current) return;
    setAnswer({
      item,
      state: res.status === "ok" ? { phase: "ready", comparison: res.data } : { phase: "error", error: res.error },
    });
  }, [item]);

  useEffect(() => {
    void compare();
  }, [compare]);

  if (!asked && state.phase === "error" && state.error.kind === "pob_unavailable") return null;
  return (
    <section
      aria-label={t("pob.title")}
      aria-live="polite"
      data-testid="build-compare"
      className="flex flex-col overflow-hidden rounded-md border border-line"
    >
      {state.phase === "loading" && (
        <div className="px-2.5 py-2">
          <Spinner label={t("pob.loading")} />
        </div>
      )}
      {state.phase === "error" && (
        <p className="px-2.5 py-2 text-xs text-muted">
          {state.error.kind === "pob_unavailable" ? t("pob.unavailable") : state.error.message}
        </p>
      )}
      {state.phase === "ready" && (
        <>
          <h2 className="border-b border-line bg-surface-2 px-2.5 py-2 text-xs text-muted">
            <span className="mr-0.5 font-medium text-fg">{t("pob.heading")}</span>{" "}
            {t("pob.buildLevel", { name: state.comparison.build.name, level: state.comparison.build.level })}
          </h2>
          <ul className="divide-y divide-line">
            {state.comparison.slots.map((slot, i) => (
              <SlotRow key={slot.slot} slot={slot} collapsed={i > 0 && !bothSlots} onEquipped={() => void compare()} />
            ))}
          </ul>
          {state.comparison.slots.some((slot) => slot.verdict === "unclear") && (
            <p className="border-t border-line px-2.5 py-2 text-xs text-muted">
              {t(state.comparison.minions ? "pob.unclearMinions" : "pob.unclearHelp")}
            </p>
          )}
        </>
      )}
    </section>
  );
}

function SlotRow({
  slot,
  collapsed,
  onEquipped,
}: {
  slot: SlotComparison_Serialize;
  collapsed: boolean;
  onEquipped: () => void;
}) {
  const { t } = useTranslation();
  const command = useCommand();
  const [equipping, setEquipping] = useState(false);
  const equip = async () => {
    setEquipping(true);
    const res = await command(commands.equipInPob(slot.slot));
    setEquipping(false);
    if (res.status === "ok") onEquipped();
  };
  const changes = slot.changes.flatMap((c) => {
    const text = formatChange(c);
    return text ? [{ stat: c.stat, text }] : [];
  });
  const equipped = slot.verdict === "equipped";

  return (
    <li className="flex flex-col gap-1.5 px-2.5 py-2 text-xs" data-testid="slot-comparison">
      <div className="flex items-center gap-1.5">
        <span className="shrink-0 font-medium text-fg">{slot.slot}</span>
        {!equipped && (
          <span className="min-w-0 flex-1 truncate text-muted" title={slot.replaces ?? undefined}>
            {slot.replaces ? t("pob.replaces", { item: slot.replaces.split(",")[0] }) : t("pob.empty")}
          </span>
        )}
        <VerdictPill verdict={slot.verdict} />
      </div>
      {!collapsed && (
        <>
          {changes.length > 0 ? (
            <dl className="flex flex-col gap-0.5">
              {STAT_GROUPS.map((group) => changes.filter((c) => group.includes(c.stat)))
                .filter((line) => line.length > 0)
                .map((line) => (
                  <div key={line[0]?.stat} className="flex flex-wrap gap-x-3 gap-y-0.5">
                    {line.map((c) => (
                      <div key={c.stat} className="flex gap-1">
                        <dt className="text-muted">{t(`pob.stat.${c.stat}`)}</dt>
                        <dd className={cx("tabular-nums", c.text.startsWith("+") ? "text-good" : "text-bad")}>
                          {c.text}
                        </dd>
                      </div>
                    ))}
                  </div>
                ))}
            </dl>
          ) : (
            !equipped && <p className="text-muted">{t("pob.noChange")}</p>
          )}
          {slot.requirements_short.length > 0 && (
            <p className="text-warn">{t("pob.requires", { list: slot.requirements_short.join(", ") })}</p>
          )}
          {slot.others_short.map((o) => (
            <p key={`${o.slot}-${o.attribute}`} className="text-warn">
              {t("pob.othersShort", {
                item: o.item ?? o.slot,
                attribute: t(`pob.stat.${o.attribute}`),
                required: Math.round(o.required ?? 0),
                have: Math.round(o.have ?? 0),
              })}
            </p>
          ))}
          {slot.not_counted.length > 0 && (
            <p className="text-muted">{t("pob.notCounted", { list: slot.not_counted.join("; ") })}</p>
          )}
          {!equipped && (
            <button
              type="button"
              disabled={equipping}
              title={t("pob.equipHelp")}
              aria-label={`${t("pob.equip")}: ${slot.slot}`}
              onClick={() => void equip()}
              className="self-start rounded text-accent underline-offset-2 hover:underline outline-none focus-visible:ring-2 focus-visible:ring-accent disabled:opacity-50"
            >
              {t("pob.equip")}
            </button>
          )}
        </>
      )}
    </li>
  );
}
