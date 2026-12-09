import { useApi } from '../../api/client';
import { defaultVacancyDirection, type VacancyDirection } from './direction';
import type { VacancyRole, VacancyRoleCatalog } from '../../../shared/contracts';

function RoleNodes({
  nodes = [],
  selected,
  onChange,
  leafOnly = false,
  depth = 0,
  flat = false,
}: {
  nodes: VacancyRole[];
  selected: number[];
  onChange: (ids: number[]) => void;
  leafOnly?: boolean;
  depth?: number;
  flat?: boolean;
}) {
  return (
    <div className="role-tree-level" data-depth={depth}>
      {nodes.map((node) => {
        const checked = selected.includes(node.id),
          disabled = leafOnly && !node.isLeaf;
        const line = (
          <label className={'role-tree-option' + (disabled ? ' category' : '')}>
            <input
              type="checkbox"
              checked={checked}
              disabled={disabled}
              onChange={(event) =>
                onChange(
                  event.target.checked
                    ? [...selected, node.id]
                    : selected.filter((id) => id !== node.id),
                )
              }
            />
            <span>{node.name}</span>
            {!flat && !node.isLeaf && <small>{node.descendantIds.length}</small>}
          </label>
        );
        return (
          <div className="role-tree-node" key={node.id}>
            {!flat && node.children?.length ? (
              <details open={depth === 0}>
                <summary>{line}</summary>
                <RoleNodes
                  nodes={node.children}
                  selected={selected}
                  onChange={onChange}
                  leafOnly={leafOnly}
                  depth={depth + 1}
                />
              </details>
            ) : (
              line
            )}
          </div>
        );
      })}
    </div>
  );
}

export function RoleTreeOptions({
  selected,
  onChange,
  leafOnly = false,
  direction,
}: {
  selected: number[];
  onChange: (ids: number[]) => void;
  leafOnly?: boolean;
  direction?: VacancyDirection;
}) {
  const query = useApi<VacancyRoleCatalog>('/api/vacancy-roles');
  const tree = Array.isArray(query.data?.tree) ? query.data.tree : [];
  const root = tree.find((role) => role.stableKey === direction);
  const nodes = !direction
    ? tree
    : root
      ? (root.children ?? [])
      : direction === defaultVacancyDirection
        ? tree
            .filter((role) => role.stableKey !== 'root-journalist')
            .flatMap((role) => role.children ?? [])
        : [];
  if (query.error) return <div className="error">Не удалось загрузить роли.</div>;
  if (!query.data) return <div className="vacancy-editor-hint">Загрузка ролей…</div>;
  return (
    <RoleNodes
      nodes={nodes}
      selected={selected}
      onChange={onChange}
      leafOnly={leafOnly}
      flat={Boolean(direction)}
    />
  );
}

export function VacancyRolePicker({
  selected,
  onChange,
}: {
  selected: number[];
  onChange: (ids: number[]) => void;
}) {
  const query = useApi<VacancyRoleCatalog>('/api/vacancy-roles');
  const leaves = Array.isArray(query.data?.leaves) ? query.data.leaves : [];
  const labels = leaves.filter((role) => selected.includes(role.id)).map((role) => role.path);
  return (
    <div className="vacancy-role-picker">
      <div className="vacancy-role-selection" aria-live="polite">
        {labels.length
          ? labels.map((label) => <span key={label}>{label}</span>)
          : 'Роли не выбраны'}
      </div>
      <div className="vacancy-role-tree-box">
        <RoleTreeOptions selected={selected} onChange={onChange} leafOnly />
      </div>
    </div>
  );
}

export function vacancyRoleText(vacancy: { role?: string; roles?: VacancyRole[] }, paths = true) {
  return vacancy.roles?.length
    ? vacancy.roles.map((role) => (paths ? role.path : role.name)).join('; ')
    : vacancy.role || '';
}
