package db

import "context"

// CalendarShows are the shows a calendar looks at: ones in these libraries
// that have aired since `since` (by their own or an episode's air date),
// and ones the user has watched any of. watching marks the latter.
func (d *DB) CalendarShows(ctx context.Context, userID string, libraryIDs []string, since string) (shows []*Item, watching map[string]bool, err error) {
	watching = map[string]bool{}
	if len(libraryIDs) == 0 {
		return nil, watching, nil
	}
	rows, err := d.QueryContext(ctx, `SELECT DISTINCT e.show_id FROM watch_state w JOIN items e ON e.id=w.item_id
		WHERE w.user_id=? AND e.kind='episode' AND e.show_id IS NOT NULL`, userID)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			watching[id] = true
		}
	}
	rows.Close()
	args := []any{}
	for _, id := range libraryIDs {
		args = append(args, id)
	}
	args = append(args, since, since, userID)
	cond, ratingArgs := andRating(ctx, "i")
	args = append(args, ratingArgs...)
	rows, err = d.QueryContext(ctx, `SELECT `+itemCols+` FROM items i WHERE i.kind='show' AND i.tmdb_id > 0
		AND i.library_id IN (`+placeholders(len(libraryIDs))+`)
		AND (i.air_date >= ?
			OR EXISTS (SELECT 1 FROM items e WHERE e.show_id=i.id AND e.kind='episode' AND e.air_date >= ?)
			OR EXISTS (SELECT 1 FROM watch_state w JOIN items e ON e.id=w.item_id WHERE w.user_id=? AND e.show_id=i.id))`+cond+`
		ORDER BY i.sort_title`, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			return nil, nil, err
		}
		shows = append(shows, it)
	}
	return shows, watching, rows.Err()
}

// CalendarMovies are the movies in these libraries that came out since
// `since` (or have no date yet), newest first: the ones whose home release
// could still be ahead.
func (d *DB) CalendarMovies(ctx context.Context, libraryIDs []string, since string, limit int) ([]*Item, error) {
	if len(libraryIDs) == 0 {
		return nil, nil
	}
	args := []any{}
	for _, id := range libraryIDs {
		args = append(args, id)
	}
	args = append(args, since)
	rated, ratedArgs := andRating(ctx, "i")
	args = append(append(args, ratedArgs...), limit)
	rows, err := d.QueryContext(ctx, `SELECT `+itemCols+` FROM items i WHERE i.kind='movie' AND i.tmdb_id > 0
		AND i.library_id IN (`+placeholders(len(libraryIDs))+`)
		AND (i.air_date = '' OR i.air_date >= ?)`+rated+`
		ORDER BY i.air_date DESC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Item
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// ManualCollectionMembers maps each item in a hand-made collection to the
// collections holding it.
func (d *DB) ManualCollectionMembers(ctx context.Context) (map[string][]string, error) {
	rows, err := d.QueryContext(ctx, `SELECT item_id, collection_id FROM collection_items`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]string{}
	for rows.Next() {
		var item, col string
		if err := rows.Scan(&item, &col); err != nil {
			return nil, err
		}
		out[item] = append(out[item], col)
	}
	return out, rows.Err()
}
