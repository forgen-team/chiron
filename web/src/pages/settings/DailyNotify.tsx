import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { List, ListRow, ListSkeleton, Section, Switch, useToast } from "@forgen-team/ui";
import { getNotifySettings, notifyKeys, putNotifySettings } from "@/src/shared/api/notify";
import { useT } from "@/src/shared/i18n";
import { LoadError } from "@/src/shared/ui/LoadState";
import { SaveError } from "@/src/shared/ui/SaveError";

/** 연결 › 하루 요약(시안 v5 conn()): '맥 알림 · 매일 09:00' 스위치 한 줄. 켜고 끄면 바로 저장하고 알린다. */
export function DailyNotify() {
  const t = useT();
  const toast = useToast();
  const queryClient = useQueryClient();
  const settings = useQuery({ queryKey: notifyKeys.settings, queryFn: getNotifySettings });
  const save = useMutation({
    mutationFn: putNotifySettings,
    onSuccess: (next) => {
      queryClient.setQueryData(notifyKeys.settings, next);
      toast.show(t(next.dailySummary ? "settings.notify.on" : "settings.notify.off"));
    },
  });
  const title = t("settings.notify.title");
  return (
    <Section variant="card" title={title}>
      {settings.isPending ? <div aria-busy="true" aria-label={title}><ListSkeleton rows={1} /></div> : null}
      {settings.isError ? <LoadError compact what={title} error={settings.error} onRetry={() => void settings.refetch()} retrying={settings.isFetching} /> : null}
      {settings.data ? (
        <div className="flex flex-col gap-3">
          <List aria-label={title}>
            <ListRow title={t("settings.notify.mac")} meta={t("settings.notify.mac_meta")}
              trailing={<Switch checked={settings.data.dailySummary} disabled={save.isPending}
                onCheckedChange={(on) => save.mutate({ dailySummary: on })} inputProps={{ "aria-label": t("settings.notify.mac") }} />} />
          </List>
          <SaveError error={save.error} />
        </div>
      ) : null}
    </Section>
  );
}
