# Campaign testing and login in development

In development and staging, manual approval schedules a campaign 15 seconds later. SMS, Bale, Rubika, and Splus schedule delivery status checks 15 and 30 seconds after dispatch. Workers process due jobs on their next poll.

With `APP_ENV=development`, customer and admin login challenges accept any six-digit code. Signup and password reset require the issued code, as do logins in staging and production.

Git now ignores the root `bin/` directory. This change removes the generated CI executable from version control.
