# Connecting devices

The web interface shows every step. This page explains what happens and what to know about each way.

- [Any device, through the phone](#any-device-through-the-phone)
- [Xiaomi, through the cloud](#xiaomi-through-the-cloud)
- [Huawei, through the cloud](#huawei-through-the-cloud)
- [Limits](#limits)

## Any device, through the phone

1. Turn on Health Connect in the app of the device.
2. Open the web interface on the phone and choose the brand. On a computer it shows a QR code for the camera of the phone instead. The page offers the app of this service for download.
3. Tap **Connect with the app** there, confirm the address and allow the access to Health Connect.

Your assistant can also give you a link to these steps, valid for 15 minutes: **"Connect my device."**

The app then sends new values about every hour, if you allow the access in the background. Otherwise it does so whenever you open it. It asks only for the kinds of data that this service stores. Steps, distance, calories, floors, elevation, water and nutrition arrive as totals per day, in which Health Connect counts steps of phone and watch once. The app needs an address with `https`.

On an iPhone, the app Health Webhook can send the values. The page shows what to enter there. The service does not store nutrition that arrives this way.

## Xiaomi, through the cloud

Choose Xiaomi in the web interface and log in on the page of Xiaomi. The service never sees your password. It keeps the login token in the directory `data`, readable for the service only.

Everybody can connect several accounts, also of different regions. Bands and watches arrive as far as the app Mi Fitness shows them.

**Scales in Xiaomi Home** are found with the same login in every region, for example a scale from China next to a watch in Europe. That includes homes that somebody else shares: everybody connects their own account. Only measurements of the account's owner are stored, not those of other people on the same scale or those that nobody has claimed in the app. Not every model shares its data: `status` says so. Devices that are only in Zepp Life do not appear.

**With a token instead:** enter it in the web interface or in `.env` as `MI_USER_ID` and `MI_PASS_TOKEN`. This is the first account of the owner. A new value there replaces what the web interface saved for it. Both values are cookies: sign in at <https://account.xiaomi.com>, open the developer tools of the browser and copy `userId` and `passToken` of `account.xiaomi.com`. **The passToken is as valuable as your password.** Never post it anywhere.

The first sync starts by itself. It fetches the last 7 days and then goes back in time until the cloud has nothing older. With several years of data this can take more than one sync. An interruption loses nothing, and `status` says as long as something is missing. `INITIAL_DAYS` limits how far it goes back.

To fetch a timespan again, for example after a correction in the cloud: `docker compose exec pulsarium /pulsarium sync -days 90`.

New values only appear after the app on your phone has synced with the band.

## Huawei, through the cloud

1. Open the web interface on an Android phone and choose Huawei. On a computer it shows a QR code for the camera of the phone instead. The page offers the app of this service for download.
2. Tap **Connect with the app** there and log in on the page of Huawei. Tick **Select all** and tap **Allow**.

The app only does this login, because it ends at an address that no browser can open. It passes a code that works once to the service, which then fetches the data itself. The app is not needed after that. Huawei ends the access after about 180 days, then log in again the same way.

If the login fails, **Copy report** in the app helps to find the reason. As an alternative, the app [Health Sync](https://play.google.com/store/apps/details?id=nl.appyhapps.healthsync) of another vendor can copy from Huawei Health to Health Connect. It costs money after a trial. Then choose **Other** instead of Huawei.

## Limits

- It is unknown which values the clouds deliver for each device and region. `status` lists what arrived, what was refused and which fields are not stored.
- Single values that were deleted in the cloud or on the phone stay in the local database.
- How far back the clouds keep data is unknown. A phone delivers what Health Connect has. Without the permission for past data these are the last 30 days.
- A device that is connected both ways appears as two sources. Do not add them up.
- What a vendor does not share with Health Connect cannot arrive, for example the Body Battery of Garmin. The app does not ask for data about the menstrual cycle and sexual activity.
- GPS tracks and the second-by-second course of workouts are not fetched.
- Huawei merges the data of all devices of an account. It delivers steps, calories, floors, resting heart rate and stress per day, and nights without the course of their stages. Single values of SpO2, blood pressure and temperature are not fetched, because no source shows how to ask for them reliably.
- If several people use one scale with the same Huawei account, their weights cannot be told apart.
- The owner, and everyone with `MCP_TOKEN`, can read the health data of all people.
