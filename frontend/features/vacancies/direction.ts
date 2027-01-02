import type { Vacancy, VacancyRole } from '../../../shared/contracts';

export const vacancyDirections = [
  ['root-it-manager', 'IT Manager'],
  ['root-journalist', 'Журналист'],
] as const;

export type VacancyDirection = (typeof vacancyDirections)[number][0];
export const defaultVacancyDirection: VacancyDirection = 'root-it-manager';
export const vacancyDirectionPath = '/api/profile/vacancy-direction';

export function directionRoleIds(catalog: VacancyRole[], direction: VacancyDirection) {
  const root = catalog.find((role) => role.parentId === null && role.stableKey === direction);
  if (!root && direction === defaultVacancyDirection) {
    const other = catalog.find(
      (role) => role.parentId === null && role.stableKey === 'root-journalist',
    );
    // Старые деревья могли не содержать ключей основных направлений.
    if (!other) return null;
    const excluded = new Set([other.id, ...other.descendantIds]);
    return new Set(catalog.filter((role) => !excluded.has(role.id)).map((role) => role.id));
  }
  return new Set(root ? [root.id, ...root.descendantIds] : []);
}

export function matchesVacancyDirection(
  vacancy: Vacancy,
  allowedRoles: ReadonlySet<number> | null,
  direction: VacancyDirection,
) {
  const roles = vacancy.roles || [];
  // Для старых карточек без структурированных ролей сохраняем прежнее направление.
  if (!roles.length) return direction === defaultVacancyDirection;
  return allowedRoles === null || roles.some((role) => allowedRoles.has(role.id));
}
