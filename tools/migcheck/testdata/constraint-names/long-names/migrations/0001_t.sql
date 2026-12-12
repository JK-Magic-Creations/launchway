CREATE TABLE probe.a_table_whose_name_is_rather_long_for_a_name_in_postgres (
    a_column_whose_name_is_also_long_enough_to_be_cut_short int,
    short int,
    CHECK (a_column_whose_name_is_also_long_enough_to_be_cut_short > 0),
    CHECK (a_column_whose_name_is_also_long_enough_to_be_cut_short < 9),
    CHECK (short > 0),
    UNIQUE (a_column_whose_name_is_also_long_enough_to_be_cut_short, short),
    UNIQUE (short, a_column_whose_name_is_also_long_enough_to_be_cut_short)
);
