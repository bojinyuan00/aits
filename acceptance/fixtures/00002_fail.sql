-- +goose Up
CREATE TABLE must_roll_back (id BIGINT);
SELECT 1 / 0;
