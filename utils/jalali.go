package utils

import (
	"fmt"
	"time"
)

// TodayJalaliTehran returns today's Jalali date in Tehran as YYYY-MM-DD.
func TodayJalaliTehran() (string, error) {
	now, err := TehranNow()
	if err != nil {
		return "", err
	}
	return GregorianToJalaliDate(now), nil
}

// GregorianToJalaliDate converts a Gregorian time to a Jalali YYYY-MM-DD
// string using integer calendar arithmetic.
func GregorianToJalaliDate(value time.Time) string {
	jy, jm, jd := gregorianToJalali(value.Year(), int(value.Month()), value.Day())
	return fmt.Sprintf("%04d-%02d-%02d", jy, jm, jd)
}

func gregorianToJalali(gy, gm, gd int) (jy, jm, jd int) {
	gDaysInMonth := [...]int{31, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31}
	gy2 := gy - 1600
	gm2 := gm - 1
	gd2 := gd - 1

	gDayNo := 365*gy2 + (gy2+3)/4 - (gy2+99)/100 + (gy2+399)/400
	for i := 0; i < gm2; i++ {
		gDayNo += gDaysInMonth[i]
	}
	if gm2 > 1 && (gy%4 == 0 && gy%100 != 0 || gy%400 == 0) {
		gDayNo++
	}
	gDayNo += gd2

	jDayNo := gDayNo - 79
	jNp := jDayNo / 12053
	jDayNo %= 12053
	jy = 979 + 33*jNp + 4*(jDayNo/1461)
	jDayNo %= 1461
	if jDayNo >= 366 {
		jy += (jDayNo - 1) / 365
		jDayNo = (jDayNo - 1) % 365
	}
	if jDayNo < 186 {
		jm = 1 + jDayNo/31
		jd = 1 + jDayNo%31
	} else {
		jm = 7 + (jDayNo-186)/30
		jd = 1 + (jDayNo-186)%30
	}
	return jy, jm, jd
}
