# Room Messenger

A minimal messenger in Go inspired by TeamSpeak 3.

# Demo

![Project Demo](assets/demo.gif)

# Tech Stack

- Go
- VueJS
- PostgreSQL
- Docker

# Requirements

- postgres 18
- go 1.27.5
- docker 29.10.1

# Key Features

- Create rooms with unique IDs
- Invite others by sharing the room invite code
- Real-time messaging
- Administrator users with ability to kick/ban
- Secure login/register via salting

# Running the application

1. Clone the repository
2. Run `make up` in the root directory to start the database
3. Run `make run` inside the root directory to start the backend server
