-- Regenerates the rescue seed files from the Supabase research database (project worldsift,
-- schema farmexc). Institutional data only: no e-mail, phone or person columns, opted-out
-- organisations excluded. The app never reads Supabase at run time; it embeds these files.
--
--   psql "$SUPABASE_DB_URL" -At -F'|' -f server/internal/rescue/seed/export.sql
--
-- Paste each result below the header lines of the matching file, sorted as the query sorts.

-- organizations.psv
select org_type::text, coalesce(country_iso2, ''), name, array_to_string(sectors, ','), coalesce(website, '')
from farmexc.organizations
where org_type in ('processor', 'importer', 'food_bank', 'humanitarian', 'logistics')
  and not coalesce(opted_out, false)
order by org_type, country_iso2, name;

-- use_pathways.psv
select commodity, pathway, coalesce(requirements, ''), coalesce(conversion_note, ''),
       coalesce(typical_buyers, ''), coalesce(source_url, '')
from farmexc.use_pathways
order by commodity, pathway;
