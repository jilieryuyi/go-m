package runtime

import "fmt"

func tableWindowCount(value Value, function string) (int, error) {
	number, ok := value.Number()
	if !ok || !number.IsInt() || !number.Num().IsInt64() {
		return 0, fmt.Errorf("%s count must be an integer in int64 range", function)
	}
	count := number.Num().Int64()
	maxInt := int64(^uint(0) >> 1)
	if count < 0 || count > maxInt {
		return 0, fmt.Errorf("%s count must be a non-negative platform-sized integer", function)
	}
	return int(count), nil
}
