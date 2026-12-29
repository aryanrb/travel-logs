-- Category budgets now use the same names as expenses, so a budget and its spending always match.
-- transport → transportation, fees → tickets, other → miscellaneous. Budget alerts already sent keep
-- their scope in step, so a renamed budget isn't alerted twice.
UPDATE trip_category_budgets SET category = CASE category
    WHEN 'transport' THEN 'transportation' WHEN 'fees' THEN 'tickets' WHEN 'other' THEN 'miscellaneous' END
WHERE category IN ('transport', 'fees', 'other');

UPDATE budget_alerts SET scope = CASE scope
    WHEN 'transport' THEN 'transportation' WHEN 'fees' THEN 'tickets' WHEN 'other' THEN 'miscellaneous' END
WHERE scope IN ('transport', 'fees', 'other');

---- create above / drop below ----

UPDATE trip_category_budgets SET category = CASE category
    WHEN 'transportation' THEN 'transport' WHEN 'tickets' THEN 'fees' WHEN 'miscellaneous' THEN 'other' END
WHERE category IN ('transportation', 'tickets', 'miscellaneous');

UPDATE budget_alerts SET scope = CASE scope
    WHEN 'transportation' THEN 'transport' WHEN 'tickets' THEN 'fees' WHEN 'miscellaneous' THEN 'other' END
WHERE scope IN ('transportation', 'tickets', 'miscellaneous');
