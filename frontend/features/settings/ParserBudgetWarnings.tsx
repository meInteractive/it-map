import { useApi } from '../../api/client';
import type { ApifyState, ApifyUsage } from './Apify';
import type { FirecrawlBudgetView, FirecrawlState } from './Firecrawl';

const thresholdUsd = 0.5;
// Эквивалент по цене пакета Hobby. Firecrawl возвращает остаток в кредитах.
const firecrawlHobbyPriceUsd = 19;
const firecrawlHobbyCredits = 5000;
const dollars = new Intl.NumberFormat('ru-RU', { maximumFractionDigits: 4 });

export default function ParserBudgetWarnings() {
  const apify = useApi<ApifyState>('/api/apify/settings');
  const firecrawl = useApi<FirecrawlState>('/api/firecrawl/settings');
  const apifyUsage = useApi<ApifyUsage>(
    apify.data?.enabled && !apify.error ? '/api/apify/usage' : null,
    { refreshIntervalMs: 30000 },
  );
  const activeMode = firecrawl.data?.enabled && !firecrawl.error ? firecrawl.data.mode : null;
  const firecrawlUsage = useApi<FirecrawlBudgetView>(
    activeMode ? '/api/firecrawl/usage?mode=' + activeMode : null,
    { refreshIntervalMs: 15000 },
  );

  const lowApify = (['free', 'starter'] as const).flatMap((profile) => {
    const remainingUsd = apifyUsage.data?.profiles[profile]?.remainingUsd;
    if (
      apifyUsage.error ||
      !apify.data?.profiles[profile]?.configured ||
      (profile === 'starter' && !apify.data.paidAllowed) ||
      typeof remainingUsd !== 'number' ||
      remainingUsd >= thresholdUsd
    ) {
      return [];
    }
    return [{ name: profile === 'free' ? 'Free' : 'Starter', remainingUsd }];
  });

  const view = firecrawlUsage.data;
  const credits = view?.budget?.remaining;
  const lowFirecrawl =
    !firecrawlUsage.error &&
    view?.mode === activeMode &&
    view?.fresh &&
    view.budget?.providerUsedEstimate != null &&
    typeof credits === 'number' &&
    credits * firecrawlHobbyPriceUsd < thresholdUsd * firecrawlHobbyCredits;

  return (
    <>
      {lowApify.length > 0 && (
        <div className="backup-warning" role="status">
          <strong>Заканчивается бюджет Apify.</strong>{' '}
          {lowApify
            .map(({ name, remainingUsd }) => `${name}: $${dollars.format(remainingUsd)}`)
            .join(' · ')}
          . Порог предупреждения — $0,50.
        </div>
      )}
      {lowFirecrawl && (
        <div className="backup-warning" role="status">
          <strong>Заканчивается бюджет Firecrawl.</strong> Остаток: {dollars.format(credits)}{' '}
          кредитов, меньше $0,50 в пересчёте по тарифу Hobby.
        </div>
      )}
    </>
  );
}
