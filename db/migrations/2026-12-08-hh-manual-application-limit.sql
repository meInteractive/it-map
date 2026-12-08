-- Ручная отметка по отдельной вакансии должна сохраняться и после десятого отклика.
DELIMITER $$
CREATE OR REPLACE TRIGGER company_applications_max_10
BEFORE INSERT ON company_applications FOR EACH ROW
BEGIN
  IF NEW.vacancy_id IS NULL AND (
    SELECT COUNT(*) FROM company_applications
    WHERE user_name = NEW.user_name AND company_name = NEW.company_name
  ) >= 10 THEN
    SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='company application limit reached';
  END IF;
END$$
DELIMITER ;
