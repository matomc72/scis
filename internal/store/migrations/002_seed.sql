-- Starter reference data. Locations, job codes and item numbers come from the
-- 2018 SwayTECH documents, renamed to Stratford. Phone numbers are 555
-- placeholders. Users are added with `scis-admin user add`, never seeded.

INSERT INTO locations (code, kind, name, address1, city, state, zip, phone, tax_rate_bp, is_test) VALUES
 ('CO',    'HOMEOFFICE', 'HOME OFFICE',            '',                    'PAINESVILLE', 'OH', '44077', '8005555555', 725, false),
 ('B100',  'BRANCH',     'BRANCH 100 PAINESVILLE', '2500 STRATFORD BLVD', 'PAINESVILLE', 'OH', '44077', '4405555555', 725, false),
 ('B999',  'BRANCH',     'TESTING BRANCH',         '2500 STRATFORD BLVD', 'PAINESVILLE', 'OH', '44077', '4405555555', 725, true),
 ('H9898', 'HUB',        'WAREHOUSE',              '',                    'PAINESVILLE', 'OH', '44077', '4405555555', 725, false),
 ('S7277', 'SERVICE',    'TESTING SERVICE CENTER', '',                    'PAINESVILLE', 'OH', '44077', '4405555555', 725, true);

-- Main-menu option codes (2018 MAIN MENU, numbers kept):
--  1 SALES  2 FRONT  3 IT  4 TRANS  5 NETARCH  6 ACCT  7 HR  8 PR  9 MKTG
-- 10 WHSE  11 FSM  12 SYS
INSERT INTO job_codes (code, title, comp, grade, menus) VALUES
 ('10-01-01', 'CHIEF EXECUTIVE OFFICER (CEO)',          'S', 'SLRY', '{SALES,FRONT,IT,TRANS,NETARCH,ACCT,HR,PR,MKTG,WHSE,FSM,SYS}'),
 ('10-01-06', 'CHIEF INFORMATION OFFICER (CIO)',        'S', 'SLRY', '{SALES,FRONT,IT,TRANS,NETARCH,ACCT,HR,PR,MKTG,WHSE,FSM,SYS}'),
 ('10-10-01', 'SERVICE DESK ASSOCIATE',                 'S', 'SLRY', '{FRONT,IT}'),
 ('30-01-01', 'GENERAL MANAGER',                        'S', 'SLRY', '{SALES,FRONT,TRANS,ACCT,WHSE}'),
 ('30-01-02', 'ASSISTANT GENERAL MANAGER',              'S', 'SLRY', '{SALES,FRONT,TRANS,WHSE}'),
 ('30-02-01', 'FRONT OFFICE ASSOCIATE',                 'S', 'SLRY', '{SALES,FRONT}'),
 ('30-03-01', 'SERVICE DESK ASSOCIATE',                 'S', 'SLRY', '{FRONT}'),
 ('30-04-01', 'TECHNOLOGY SPECIALIST ASSOCIATE',        'S', 'SLRY', '{FRONT}'),
 ('30-05-01', 'CUSTOMER SERVICE REPRESENTATIVE ASSOCIATE', 'S', 'SLRY', '{SALES,FRONT}'),
 ('30-05-02', 'CUSTOMER SERVICE REPRESENTATIVE ASSOCIATE', 'H', 'HPG1', '{SALES,FRONT}');

INSERT INTO items (item_no, description, price_cents, tax, status, enter_price, enter_desc, service) VALUES
 (1,   'MOZILLA FIREFOX COURTESY INSTALL',               0, 'N', 'A', false, false, true),
 (2,   'GOOGLE CHROME COURTESY INSTALL',                 0, 'N', 'A', false, false, true),
 (3,   'VLC MEDIA PLAYER COURTESY INSTALL',              0, 'N', 'A', false, false, true),
 (4,   'K-LITE CODECS (MEDIA) COURTESY INSTALL',         0, 'N', 'A', false, false, true),
 (5,   '.NET 4.8 COURTESY INSTALL',                      0, 'N', 'A', false, false, true),
 (8,   'ADOBE ACROBAT READER COURTESY INSTALL',          0, 'N', 'A', false, false, true),
 (12,  '7-ZIP COURTESY INSTALL',                         0, 'N', 'A', false, false, true),
 (14,  'MALWAREBYTES COURTESY INSTALL',                  0, 'N', 'A', false, false, true),
 (15,  'MALWAREBYTES LICENSE FOR 1-PC/1-YR',          3999, 'T1','A', false, false, false),
 (16,  'MALWAREBYTES LICENSE FOR 1-PC/2-YR',          6998, 'T1','A', false, false, false),
 (17,  'STANDARD HOURLY LABOR CHARGE',                6000, 'N', 'A', false, false, true),
 (18,  'EXPRESS HOURLY LABOR CHARGE',                 8000, 'N', 'A', false, false, true),
 (19,  'BUSINESS HOURLY LABOR CHARGE - NO SLA',       8000, 'N', 'A', false, false, true),
 (20,  'STRATFORD EXTENDED WARRANTY - 3-YR',          9999, 'T1','A', false, false, false),
 (21,  'BUILD DEVICE CONFIGURE PRICE',                   0, 'T1','A', true,  true,  true),
 (22,  'VIRUS SCAN AND REMOVAL',                      2999, 'N', 'A', false, false, true),
 (23,  'BUSINESS SERVICE CALL',                          0, 'N', 'A', true,  true,  true),
 (24,  'CONSUMER SERVICE CALL',                          0, 'N', 'A', true,  true,  true),
 (25,  'CELL PHONE SCREEN REPAIR',                    5999, 'T1','A', false, false, true),
 (28,  'BRAVE WEB BROWSER COURTESY INSTALL',             0, 'N', 'A', false, false, true),
 (96,  'STRATFORD CREDIT - CREDIT CARD PAYMENT',         0, 'N', 'A', true,  false, false),
 (97,  'ACCOUNT PAYMENT',                                0, 'N', 'A', true,  false, false),
 (98,  'NON-TAX ITEM (CODE 98)',                         0, 'N', 'A', true,  true,  false),
 (99,  'TAXED ITEM (CODE 99)',                           0, 'T1','A', true,  true,  false),
 (100, 'NEW SLA ACQUIRE - SAVE 20% OFF INITIAL SIGN-UP', 0, 'N', 'A', false, false, false),
 (998, 'MILITARY DISCOUNT ON SERVICE - 25%',             0, 'N', 'A', false, false, false),
 (755760, 'USB-C 6FT CHARGING CABLE',                 1998, 'T1','A', false, false, false),
 (760243, 'HP ENVY PHOTO 7855 ALL-IN-ONE PRINTER',   25000, 'T1','A', false, false, false),
 (854690, 'DELL OPTIPLEX 9090 MICRO - REFURBISHED',  17500, 'T1','R', false, false, false);
