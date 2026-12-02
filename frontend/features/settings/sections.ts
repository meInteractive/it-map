export const settingsSections = (admin: boolean, canManageUsers = false) =>
  [
    ['general', 'Общие'],
    ['resume', 'Резюме'],
    ...(admin
      ? [
          ['roles', 'Роли'],
          ['prompts', 'Промты'],
          ['parsing', 'Парсинг вакансий'],
          ['ai', 'Нейросети'],
          ['docs', 'Документация'],
          ...(canManageUsers ? ([['users', 'Пользователи']] as const) : []),
        ]
      : []),
  ] as const;
